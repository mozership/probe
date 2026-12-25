package display

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fatih/color"
	"github.com/mattn/go-isatty"
	"golang.org/x/term"

	"github.com/mozership/probe/internal/mask"
	"github.com/mozership/probe/internal/outcome"
	"github.com/mozership/probe/internal/textwidth"
)

// liveInterval is how often what is shown of the running jobs is redrawn.
const liveInterval = 110 * time.Millisecond

// maxLiveJobs is how many running jobs are shown at most. The others are
// told by their number.
const maxLiveJobs = 8

// starFrames are a star that twinkles. Each is a character that takes one
// column whatever the locale of the terminal and sits in the middle of the
// line, where . and * would seem to jump. The small ones come more than once,
// so that the star is dim for a while before it flares up.
var starFrames = []rune("⋅⋅⁘⁘+∗✶✸✶∗+⁘⁘")

// liveColors are the colors of the star, of the name of a step and of the
// light that passes over the name.
type liveColors struct {
	star, step, glow *color.Color
}

// liveColorsOn returns the colors for a terminal with a light background or
// a dark one. They are of the 256 color palette, which more terminals show
// than RGB. Pale colors, and white above all, cannot be seen on a light
// background.
func liveColorsOn(light bool) liveColors {
	if light {
		return liveColors{star: color.New(38, 5, 172), step: color.New(38, 5, 24), glow: color.New(38, 5, 32)}
	}
	return liveColors{star: color.New(38, 5, 221), step: color.New(38, 5, 110), glow: color.New(color.FgHiWhite)}
}

// liveStep is a step a job is at.
type liveStep struct {
	outcome.Progress
	// since is what the time shown is counted from: the start of the step,
	// or, when a run of a repeated job begins with the step the run before
	// was at, of that one, for the time not to begin from zero in each run.
	since time.Time
}

// liveJob is where a job that runs is at. The runs of a job can overlap.
type liveJob struct {
	// runs are the steps of the runs that are not over, by their number.
	runs map[int]liveStep
	// last is the step that was shown last. It stays between two runs.
	last liveStep
}

// show returns the step to show: that of the last run started of those that
// are not over.
func (j *liveJob) show() liveStep {
	if len(j.runs) > 0 {
		j.last = j.runs[slices.Max(slices.Collect(maps.Keys(j.runs)))]
	}
	return j.last
}

// liveJobs are the jobs of a run as they are shown while they run. The jobs
// tell it where they are at from goroutines of their own.
type liveJobs struct {
	mu      sync.Mutex
	order   []string
	names   map[string]string // as they are, by which labels are made
	labels  map[string]string
	gen     uint64 // of the masker the labels were made with
	running map[string]*liveJob
	done    int
	masker  *mask.Masker
}

func (l *liveJobs) reset(order []string, masker *mask.Masker) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.order, l.masker = order, masker
	l.names, l.labels, l.running, l.done = nil, nil, make(map[string]*liveJob), 0
}

func (l *liveJobs) label(name func(id string) string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.names = make(map[string]string, len(l.order))
	for _, id := range l.order {
		l.names[id] = name(id)
	}
	l.relabelLocked()
}

// relabelLocked makes the labels of the names. They are masked before they
// are cut short; see StreamReporter.LabelJobs.
func (l *liveJobs) relabelLocked() {
	l.gen = l.masker.Generation()
	l.labels = jobLabels(l.order, func(id string) string {
		return l.masker.String(l.names[id])
	})
}

// start shows that the job is at a step that starts at now.
func (l *liveJobs) start(jobID string, p outcome.Progress, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	j, ok := l.running[jobID]
	if !ok {
		j = &liveJob{runs: make(map[int]liveStep)}
		l.running[jobID] = j
	} else if was := j.show(); was.Run != p.Run && was.Name == p.Name {
		now = was.since
	}
	j.runs[p.Run] = liveStep{Progress: p, since: now}
}

// update shows that the step the job is at is further on.
func (l *liveJobs) update(jobID string, p outcome.Progress) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if j, ok := l.running[jobID]; ok {
		if was, ok := j.runs[p.Run]; ok {
			j.runs[p.Run] = liveStep{Progress: p, since: was.since}
		}
	}
}

// finishRun has a run of the job not shown any more, as long as another is
// at work.
func (l *liveJobs) finishRun(jobID string, run int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if j, ok := l.running[jobID]; ok {
		j.show()
		delete(j.runs, run)
	}
}

func (l *liveJobs) finish(jobID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.running, jobID)
	l.done++
}

// lines returns the lines to show at now, for a terminal of width by height:
// one for each running job, in the order of the workflow, and one that
// counts the jobs. tick counts the redraws, which move the star and the
// light.
func (l *liveJobs) lines(colors liveColors, tick int, now time.Time, width, height int) []liveLine {
	l.mu.Lock()
	defer l.mu.Unlock()

	// A name can hold a credential that was learned after it was labelled.
	if l.names != nil && l.gen != l.masker.Generation() {
		l.relabelLocked()
	}

	// A line that fills the terminal would leave the cursor past its end.
	width--
	most := max(min(maxLiveJobs, height-2), 1)
	var out []liveLine
	more := 0
	for i, id := range l.order {
		j, ok := l.running[id]
		if !ok {
			continue
		}
		if len(out) == most {
			more++
			continue
		}
		out = append(out, l.jobLine(colors, i, id, j.show(), tick, now).fit(width))
	}

	count := liveLine{{text: "  "}}
	if len(out) == 0 {
		count = liveLine{star(colors, tick), {text: " "}}
	}
	text := fmt.Sprintf("jobs %d/%d", l.done, len(l.order))
	if more > 0 {
		text = fmt.Sprintf("+%d more  %s", more, text)
	}
	return append(out, append(count, segment{text: text, color: ColorDim()}).fit(width))
}

// jobLine is the line of the job at index i of the workflow.
func (l *liveJobs) jobLine(colors liveColors, i int, id string, j liveStep, tick int, now time.Time) liveLine {
	label, ok := l.labels[id]
	if !ok {
		label = id
	}
	// The star is slower while the step waits, and those of jobs that run
	// at once do not twinkle together.
	at := tick
	if j.Wait != "" {
		at /= 2
	}
	line := liveLine{
		star(colors, at+i*5),
		{text: " " + label},
		{text: " › ", color: ColorDim()},
		{text: textwidth.OneLine(l.masker.String(j.Name)), color: colors.step, glowColor: colors.glow, glow: tick*3/2 + 1, name: true},
	}
	if j.Runs > 1 {
		line = append(line, segment{text: fmt.Sprintf("  run %d/%d", j.Run, j.Runs), color: ColorWarning()})
	}
	if j.Attempt > 1 {
		line = append(line, segment{text: fmt.Sprintf("  retry %d/%d", j.Attempt, j.Attempts), color: ColorWarning()})
	}
	if j.Wait != "" {
		line = append(line, segment{text: fmt.Sprintf("  (%s wait)", j.Wait), color: ColorWarning()})
	}
	return append(line, segment{text: "  " + formatElapsed(now.Sub(j.since)), color: ColorDim()})
}

func star(colors liveColors, at int) segment {
	return segment{text: string(starFrames[at%len(starFrames)]), color: colors.star}
}

// formatElapsed is d in tenths of a second, or from a minute on in minutes
// and seconds.
func formatElapsed(d time.Duration) string {
	d = max(d, 0)
	if d < time.Minute {
		return fmt.Sprintf("%.1fs", d.Truncate(100*time.Millisecond).Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d/time.Minute), int(d%time.Minute/time.Second))
}

// segment is a part of a line in one color, or in none when it is nil.
type segment struct {
	text  string
	color *color.Color
	// glow is where the light that passes over the text is, from 1, and
	// glowColor its color. Zero has none.
	glow      int
	glowColor *color.Color
	// name marks the text cut first when the line is too long.
	name bool
}

func (s segment) String() string {
	if s.color == nil {
		return s.text
	}
	if s.glow == 0 || color.NoColor {
		return s.color.Sprint(s.text)
	}
	chars := textwidth.Split(s.text)
	// The light stays past the end for a while before it comes again.
	at := (s.glow - 1) % (len(chars) + 10)
	from, to := min(max(at-1, 0), len(chars)), min(at+2, len(chars))
	var b strings.Builder
	for _, part := range []struct {
		chars []string
		color *color.Color
	}{{chars[:from], s.color}, {chars[from:to], s.glowColor}, {chars[to:], s.color}} {
		if len(part.chars) > 0 {
			b.WriteString(part.color.Sprint(strings.Join(part.chars, "")))
		}
	}
	return b.String()
}

// liveLine is a line shown while jobs run.
type liveLine []segment

func (l liveLine) width() int {
	w := 0
	for _, s := range l {
		w += textwidth.Width(s.text)
	}
	return w
}

func (l liveLine) String() string {
	var b strings.Builder
	for _, s := range l {
		b.WriteString(s.String())
	}
	return b.String()
}

// minLiveName is how many columns of the name of a step are kept before
// what follows it is cut.
const minLiveName = 8

// fit cuts the line to width: the name of the step first, for the time after
// it to stay in sight, and then the end of the line.
func (l liveLine) fit(width int) liveLine {
	over := l.width() - width
	if over <= 0 {
		return l
	}
	out := make(liveLine, 0, len(l))
	left := width
	for _, s := range l {
		if s.name {
			w := textwidth.Width(s.text)
			s.text = textwidth.Truncate(s.text, max(w-over, min(w, minLiveName)))
		}
		s.text = textwidth.Truncate(s.text, left)
		left -= textwidth.Width(s.text)
		out = append(out, s)
	}
	return out
}

// live draws the lines of the running jobs over those it drew before. Its
// methods are called with Printer.writeMu held.
type live struct {
	out *os.File
	// size returns the width and the height of the terminal, and enabled
	// whether out is one; tests replace them, and write.
	size    func() (width, height int)
	enabled func() bool
	write   func(s string)
	// light returns whether the background of the terminal is light. It is
	// asked before the first draw, and colors is nil until then.
	light  func() bool
	colors *liveColors

	jobs *liveJobs
	tick int
	// stop ends the redraws; nil when nothing is shown.
	stop chan struct{}
	// drawn are the widths of the lines on the terminal.
	drawn []int
}

func newLive(out *os.File) *live {
	return &live{
		out: out,
		size: func() (int, int) {
			w, h, err := term.GetSize(int(out.Fd()))
			if err != nil || w <= 0 || h <= 0 {
				return 80, 24
			}
			return w, h
		},
		enabled: func() bool {
			return isatty.IsTerminal(out.Fd()) && os.Getenv("TERM") != "dumb"
		},
		write: func(s string) { _, _ = out.WriteString(s) },
		light: func() bool { return !color.NoColor && lightTerminal() },
	}
}

// home returns what moves the cursor to the start of the first line drawn.
// A line drawn before the terminal was made narrower takes more rows now.
func (l *live) home(width int) string {
	rows := 0
	for _, w := range l.drawn {
		rows += max((w+width-1)/width, 1)
	}
	if rows > 1 {
		return fmt.Sprintf("\r\033[%dA", rows-1)
	}
	return "\r"
}

func (l *live) draw() {
	if l.jobs == nil {
		return
	}
	if l.colors == nil {
		colors := liveColorsOn(l.light())
		l.colors = &colors
	}
	width, height := l.size()
	var b strings.Builder
	b.WriteString(l.home(width))
	l.drawn = l.drawn[:0]
	for i, line := range l.jobs.lines(*l.colors, l.tick, time.Now(), width, height) {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(line.String() + "\033[K")
		l.drawn = append(l.drawn, line.width())
	}
	b.WriteString("\033[J")
	l.write(b.String())
}

func (l *live) clear() {
	if len(l.drawn) == 0 {
		return
	}
	width, _ := l.size()
	l.write(l.home(width) + "\033[J")
	l.drawn = l.drawn[:0]
}

// watch has the printer show jobs once it is started.
func (p *Printer) watch(jobs *liveJobs) {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if p.live != nil {
		p.live.jobs = jobs
	}
}

// startLive starts to show the running jobs, unless they are shown already
// or there is no terminal to show them on. The first redraw comes after
// liveInterval, so that a run shorter than that shows none.
func (p *Printer) startLive() {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	l := p.live
	if l == nil || l.stop != nil || !l.enabled() {
		return
	}
	stop := make(chan struct{})
	l.stop = stop
	l.write("\033[?25l")
	go func() {
		ticker := time.NewTicker(liveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
			}
			p.writeMu.Lock()
			// It may have been stopped, and started again, meanwhile.
			if l.stop == stop {
				l.tick++
				l.draw()
			}
			p.writeMu.Unlock()
		}
	}()
}

// stopLive takes the running jobs off the terminal, and reports whether they
// were shown.
func (p *Printer) stopLive() bool {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	l := p.live
	if l == nil || l.stop == nil {
		return false
	}
	close(l.stop)
	l.stop = nil
	l.clear()
	l.write("\033[?25h")
	return true
}

// liftLive takes the running jobs off the terminal for something else to be
// written there, and returns what puts them back under it. It is called with
// writeMu held.
func (p *Printer) liftLive() (putBack func()) {
	l := p.live
	if l == nil || len(l.drawn) == 0 {
		return func() {}
	}
	l.clear()
	return l.draw
}
