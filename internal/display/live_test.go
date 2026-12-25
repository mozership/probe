package display

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fatih/color"

	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/textwidth"
)

func plainLines(t *testing.T) {
	t.Helper()
	was := color.NoColor
	color.NoColor = true
	t.Cleanup(func() { color.NoColor = was })
}

func newTestJobs(ids ...string) *liveJobs {
	l := &liveJobs{}
	l.reset(ids, nil)
	return l
}

// shown returns the lines without the star, which moves.
func shown(l *liveJobs, now time.Time, width, height int) []string {
	var out []string
	for _, line := range l.lines(liveColorsOn(false), 0, now, width, height) {
		_, rest, _ := strings.Cut(line.String(), " ")
		out = append(out, strings.TrimSpace(rest))
	}
	return out
}

func wantLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("shown:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestLiveJobs_Lines(t *testing.T) {
	plainLines(t)
	base := time.Now()
	l := newTestJobs("a", "b", "c")
	l.label(func(id string) string { return map[string]string{"a": "Sign up", "b": "Health", "c": "Search"}[id] })
	wantLines(t, shown(l, base, 80, 24), "jobs 0/3")

	// A step that is over is not shown because it was the last to start:
	// its job is, for as long as it runs.
	l.start("c", outcome.Progress{Name: "Index"}, base)
	l.start("a", outcome.Progress{Name: "Token"}, base.Add(time.Second))
	l.start("b", outcome.Progress{Name: "Ping"}, base.Add(time.Second))
	l.finish("b")
	l.update("a", outcome.Progress{Name: "Token", Attempt: 1, Attempts: 5})
	now := base.Add(2500 * time.Millisecond)
	wantLines(t, shown(l, now, 80, 24), "Sign up › Token  1.5s", "Search › Index  2.5s", "jobs 1/3")

	l.update("a", outcome.Progress{Name: "Token", Attempt: 2, Attempts: 5})
	l.update("c", outcome.Progress{Name: "Index", Wait: "3s"})
	wantLines(t, shown(l, now, 80, 24), "Sign up › Token  retry 2/5  1.5s", "Search › Index  (3s wait)  2.5s", "jobs 1/3")
}

func TestLiveJobs_Repeat(t *testing.T) {
	plainLines(t)
	base := time.Now()
	at := func(d time.Duration) time.Time { return base.Add(d) }
	l := newTestJobs("a")

	// The time goes on from run to run of the same step, also between them.
	l.start("a", outcome.Progress{Name: "ping", Run: 1, Runs: 20}, base)
	l.finishRun("a", 1)
	wantLines(t, shown(l, at(time.Second), 80, 24), "a › ping  run 1/20  1.0s", "jobs 0/1")
	l.start("a", outcome.Progress{Name: "ping", Run: 2, Runs: 20}, at(4*time.Second))
	wantLines(t, shown(l, at(5*time.Second), 80, 24), "a › ping  run 2/20  5.0s", "jobs 0/1")

	// Another step has a time of its own.
	l.start("a", outcome.Progress{Name: "check", Run: 2, Runs: 20}, at(5*time.Second))
	wantLines(t, shown(l, at(6*time.Second), 80, 24), "a › check  run 2/20  1.0s", "jobs 0/1")
}

// Of the runs that overlap the last one started is shown, until it is over
// while an earlier one is still at work.
func TestLiveJobs_OverlappingRuns(t *testing.T) {
	plainLines(t)
	base := time.Now()
	now := base.Add(5 * time.Second)
	l := newTestJobs("a")
	l.start("a", outcome.Progress{Name: "slow", Run: 1, Runs: 2}, base)
	l.start("a", outcome.Progress{Name: "quick", Run: 2, Runs: 2}, base.Add(4*time.Second))
	l.update("a", outcome.Progress{Name: "slow", Run: 1, Runs: 2, Attempt: 2, Attempts: 3})
	wantLines(t, shown(l, now, 80, 24), "a › quick  run 2/2  1.0s", "jobs 0/1")

	l.finishRun("a", 2)
	wantLines(t, shown(l, now, 80, 24), "a › slow  run 1/2  retry 2/3  5.0s", "jobs 0/1")
	l.start("a", outcome.Progress{Name: "last", Run: 1, Runs: 2}, now)
	wantLines(t, shown(l, now, 80, 24), "a › last  run 1/2  0.0s", "jobs 0/1")
}

// A credential learned after the jobs were labelled is hidden in a label,
// also where the label is cut short within it.
func TestLiveJobs_MasksWhatIsLearned(t *testing.T) {
	plainLines(t)
	const token = "tok-0123456789abcdef"
	masker := mask.New(nil, nil)
	l := &liveJobs{}
	l.reset([]string{"a"}, masker)
	l.label(func(string) string { return "Deploy with " + token })
	l.start("a", outcome.Progress{Name: "one"}, time.Now())
	if got := shown(l, time.Now(), 80, 24)[0]; !strings.Contains(got, "tok-") {
		t.Fatalf("shown = %q, want the name before the token is learned", got)
	}
	masker.Learn(map[string]any{"headers": map[string]any{"Authorization": token}})
	if got := shown(l, time.Now(), 80, 24)[0]; strings.Contains(got, "tok-") {
		t.Errorf("shown = %q, want the token masked", got)
	}
}

func TestLiveJobs_FitsTheTerminal(t *testing.T) {
	plainLines(t)
	base := time.Now()
	var ids []string
	for i := range 12 {
		ids = append(ids, fmt.Sprintf("job%d", i))
	}
	l := newTestJobs(ids...)
	for _, id := range ids {
		l.start(id, outcome.Progress{Name: "検索のインデックスを作成して\n結果を確かめる", Attempt: 2, Attempts: 3}, base)
	}

	if got := shown(l, base, 80, 24); len(got) != maxLiveJobs+1 || got[maxLiveJobs] != "+4 more  jobs 0/12" {
		t.Errorf("shown = %q, want %d jobs and the number of the others", got, maxLiveJobs)
	}
	if got := shown(l, base, 80, 5); len(got) != 4 || got[3] != "+9 more  jobs 0/12" {
		t.Errorf("shown in 5 rows = %q", got)
	}
	// The name is cut before the time.
	if got := shown(l, base, 40, 24)[0]; !strings.HasSuffix(got, "…  retry 2/3  0.0s") {
		t.Errorf("shown in 40 columns = %q", got)
	}
	for width := range 60 {
		for _, line := range l.lines(liveColorsOn(false), 3, base, width+1, 24) {
			if w := textwidth.Width(line.String()); w > width {
				t.Fatalf("a line of %d columns in a terminal of %d: %q", w, width+1, line)
			}
		}
	}
}

// A secret is hidden before the name is cut, as the masker would not find
// the rest of it after.
func TestLiveJobs_Masks(t *testing.T) {
	plainLines(t)
	l := &liveJobs{}
	l.reset([]string{"a"}, mask.New([]string{"TOKEN"}, map[string]string{"TOKEN": "s3cr3t-value-long"}))
	l.label(func(string) string { return "with s3cr3t-value-long" })
	l.start("a", outcome.Progress{Name: "use s3cr3t-value-long"}, time.Now())
	for width := range 80 {
		for _, line := range l.lines(liveColorsOn(false), 0, time.Now(), width+1, 24) {
			if strings.Contains(line.String(), "s3c") {
				t.Fatalf("the secret is shown: %q", line)
			}
		}
	}
}

func TestStarFrames_OneColumn(t *testing.T) {
	for _, r := range starFrames {
		if w := textwidth.Width(string(r)); w != 1 {
			t.Errorf("%q takes %d columns", r, w)
		}
	}
}

func TestFormatElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{
		-time.Second:                   "0.0s",
		1290 * time.Millisecond:        "1.2s",
		59999 * time.Millisecond:       "59.9s",
		time.Minute:                    "1m00s",
		61*time.Minute + 5*time.Second: "61m05s",
	} {
		if got := formatElapsed(d); got != want {
			t.Errorf("formatElapsed(%v) = %q, want %q", d, got, want)
		}
	}
}

// The light changes the colors of a name and not its text.
func TestSegment_Glow(t *testing.T) {
	defer func(was bool) { color.NoColor = was }(color.NoColor)
	color.NoColor = false
	codes := regexp.MustCompile("\033\\[[0-9;]*m")
	colors := liveColorsOn(false)
	for glow := range 30 {
		got := segment{text: "作成e\u0301x", color: colors.step, glow: glow, glowColor: colors.glow}.String()
		if codes.ReplaceAllString(got, "") != "作成e\u0301x" || !strings.Contains(got, "e\u0301") {
			t.Fatalf("glow %d = %q", glow, got)
		}
	}
}

// screen is a terminal that knows what the live lines and the printer write.
type screen struct {
	rows []string
	row  int
	// start is whether the cursor is at the start of the row, where what is
	// written takes the place of what the row had.
	start bool
}

var escape = regexp.MustCompile("^\033\\[(\\??[0-9;]*)([A-Za-z])")

func (s *screen) Write(b []byte) (int, error) {
	text := string(b)
	for text != "" {
		for len(s.rows) <= s.row {
			s.rows = append(s.rows, "")
		}
		if m := escape.FindStringSubmatch(text); m != nil {
			switch m[2] {
			case "A":
				n, _ := strconv.Atoi(m[1])
				s.row -= n
			case "J":
				s.rows = s.rows[:s.row+1]
				if s.start {
					s.rows[s.row] = ""
				}
			}
			text = text[len(m[0]):]
			continue
		}
		r := []rune(text)[0]
		text = text[len(string(r)):]
		switch r {
		case '\n':
			s.row++
			s.start = true
		case '\r':
			s.start = true
		default:
			if s.start {
				s.rows[s.row], s.start = "", false
			}
			s.rows[s.row] += string(r)
		}
	}
	return len(b), nil
}

func newLivePrinter(jobs *liveJobs) (*Printer, *screen) {
	s := &screen{}
	p := NewPrinterTo(false, s, s)
	p.live = &live{
		jobs:    jobs,
		size:    func() (int, int) { return 80, 24 },
		enabled: func() bool { return true },
		write:   func(text string) { _, _ = s.Write([]byte(text)) },
		light:   func() bool { return false },
	}
	return p, s
}

func (p *Printer) redraw() {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	p.live.draw()
}

// What is printed while jobs run is put above their lines, and nothing of
// the lines is left once they are stopped.
func TestPrinter_WritesAboveLiveLines(t *testing.T) {
	plainLines(t)
	jobs := newTestJobs("a", "b")
	p, s := newLivePrinter(jobs)
	p.live.stop = make(chan struct{})

	jobs.start("a", outcome.Progress{Name: "one"}, time.Now())
	jobs.start("b", outcome.Progress{Name: "two"}, time.Now())
	p.redraw()
	p.redraw()
	p.LogWarn("careful")
	_, _ = p.LogWriter().Write([]byte("a record\n"))
	if len(s.rows) != 5 || s.rows[0] != "[WARN] careful" || s.rows[1] != "a record" || !strings.Contains(s.rows[3], "b › two") {
		t.Fatalf("the terminal shows:\n%s", strings.Join(s.rows, "\n"))
	}

	jobs.finish("a")
	p.redraw()
	if len(s.rows) != 4 || !strings.Contains(s.rows[2], "b › two") || !strings.Contains(s.rows[3], "jobs 1/2") {
		t.Fatalf("after a job is done the terminal shows:\n%s", strings.Join(s.rows, "\n"))
	}

	p.StopSpinner()
	p.StopSpinner()
	p.Fprint(p.Out(), "report\n")
	if got := strings.TrimRight(strings.Join(s.rows, "\n"), "\n"); got != "[WARN] careful\na record\nreport" {
		t.Errorf("after the run the terminal shows:\n%s", got)
	}
}

func TestLive_HomeAfterResize(t *testing.T) {
	l := &live{drawn: []int{79, 10}}
	if got := l.home(80); got != "\r\033[1A" {
		t.Errorf("home(80) = %q", got)
	}
	// The first line is wrapped into two rows by now.
	if got := l.home(40); got != "\r\033[2A" {
		t.Errorf("home(40) = %q", got)
	}
}

// Run with -race: the redraws, the jobs and the printer go on at once.
func TestPrinter_LiveConcurrently(t *testing.T) {
	jobs := newTestJobs("a", "b", "c")
	p, _ := newLivePrinter(jobs)
	p.StartSpinner()
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b", "c"} {
		wg.Go(func() {
			for i := range 30 {
				jobs.start(id, outcome.Progress{Name: fmt.Sprint(i)}, time.Now())
				p.LogWarn("w")
				time.Sleep(5 * time.Millisecond)
			}
			jobs.finish(id)
		})
	}
	resume := p.pauseSpinner()
	resume()
	wg.Wait()
	p.StopSpinner()
	if p.live.stop != nil || len(p.live.drawn) != 0 {
		t.Error("something is still shown")
	}
}

func TestPrinter_LiveNeedsATerminal(t *testing.T) {
	var out bytes.Buffer
	for name, set := range map[string]func(*Printer){
		"no terminal": func(p *Printer) { p.live.enabled = func() bool { return false } },
		"verbose":     func(p *Printer) { p.verbose = true },
	} {
		p, _ := newLivePrinter(newTestJobs("a"))
		p.live.write = func(s string) { out.WriteString(s) }
		set(p)
		p.StartSpinner()
		p.StopSpinner()
		if out.Len() != 0 {
			t.Errorf("%s: wrote %q", name, out.String())
		}
	}
}

// The background is asked for once, and the colors follow it.
func TestLive_ColorsFollowBackground(t *testing.T) {
	defer func(was bool) { color.NoColor = was }(color.NoColor)
	color.NoColor = false
	for light, want := range map[bool][]string{
		false: {"\033[38;5;221m", "\033[38;5;110m"},
		true:  {"\033[38;5;172m", "\033[38;5;24m"},
	} {
		jobs := newTestJobs("a")
		p, _ := newLivePrinter(jobs)
		asked := 0
		p.live.light = func() bool { asked++; return light }
		var out string
		p.live.write = func(s string) { out += s }
		jobs.start("a", outcome.Progress{Name: "a long name"}, time.Now())
		p.redraw()
		p.redraw()
		for _, code := range want {
			if !strings.Contains(out, code) {
				t.Errorf("light %v: %q does not have %q", light, out, code)
			}
		}
		if asked != 1 {
			t.Errorf("light %v: the background was asked for %d times, want once", light, asked)
		}
	}
}
