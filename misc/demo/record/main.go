// Command record records the demo in the README and the docs: demo.svg and
// demo-ja.svg, in misc for the README and in docs/public for the site.
//
// It builds probe and the sign-up service in misc/demo/server, runs the
// commands of the demo in a terminal of their own, and draws what they
// printed as an animated SVG. Nothing in the picture is written by hand but
// the comment lines above the commands: the commands are the ones that ran,
// and the output is theirs.
//
// It is a module of its own, so that the terminal it runs the commands in is
// no dependency of Probe. Run it from its directory:
//
//	go run .
//
// To look at one moment of the picture, write it as it stands 12 seconds in,
// without the animation, to misc/demo/frame.svg:
//
//	go run . -freeze 12s
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/creack/pty"
)

const (
	root         = "../../.."
	workflowFile = "../signup.yml"
	frameFile    = "../frame.svg"
)

// demos are the pictures, one for each language.
var demos = []struct {
	lang string
	// paths are where the picture is written. The site is built from docs/
	// alone, so it has a copy of its own.
	paths []string
	// captions are what each scene is about, typed as a comment above its
	// command, so that the eye stays where the command and its output are.
	captions [3]string
}{
	{
		lang:  "en",
		paths: []string{"../../demo.svg", "../../../docs/public/demo.svg"},
		captions: [3]string{
			"An AI agent wrote this E2E test. Find its mistakes before it runs.",
			"Fixed. The test calls the API, then queries the row the API wrote.",
			"On a system it must not change, refuse writes before they are sent.",
		},
	},
	{
		lang:  "ja",
		paths: []string{"../../demo-ja.svg", "../../../docs/public/demo-ja.svg"},
		captions: [3]string{
			"AIエージェントが書いたE2Eテストの誤りを、実行前に見つける",
			"直したテストは、APIを呼び、DBに書き込まれた行を問い合わせる",
			"変更されては困る環境では、書き込みを送信前に拒否する",
		},
	},
}

// mistakes are those an agent makes, which the draft of the workflow has: a
// key under `with` and a key of the step misspelled, and an output read by a
// wrong name.
var mistakes = []struct{ right, wrong string }{
	{"      body:\n", "      bdoy:\n"},
	{
		`    test: res.code == 201 && res.body.status == "pending"` + "\n",
		`    tset: res.code == 201 && res.body.status == "pending"` + "\n",
	},
	{
		`      params: ["{{outputs.create.user_id}}"]` + "\n" + `    test: res.rows[0].status == "active"`,
		`      params: ["{{outputs.create.userid}}"]` + "\n" + `    test: res.rows[0].status == "active"`,
	},
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("record: ")
	freeze := flag.Duration("freeze", -1, "write misc/demo/frame.svg, the picture at this time, and nothing else")
	lang := flag.String("lang", "en", "the language of the frame -freeze writes, en or ja")
	flag.Parse()
	if err := run(*freeze, *lang); err != nil {
		log.Fatal(err)
	}
}

func run(freeze time.Duration, lang string) error {
	if lang != "en" && lang != "ja" {
		return fmt.Errorf("no demo in %q; it is en or ja", lang)
	}
	out, err := record()
	if err != nil {
		return err
	}
	for _, d := range demos {
		paths := d.paths
		if freeze >= 0 {
			if d.lang != lang {
				continue
			}
			paths = []string{frameFile}
		}
		p, err := draw(d.captions, out)
		if err != nil {
			return err
		}
		svg := p.render(freeze)
		for _, path := range paths {
			if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
				return err
			}
			fmt.Println(path)
		}
	}
	return nil
}

// The commands of the demo, as they are typed in the picture and run.
const (
	checkCommand   = "probe check signup.yml"
	runCommand     = "probe signup.yml"
	refusedCommand = "probe --read-only signup.yml 2>/dev/null"
)

// outputs are what the commands printed.
type outputs struct {
	checkDraft, checkFixed, run, refused string
}

// record runs the commands of the demo against the sign-up service.
func record() (out outputs, err error) {
	work, err := os.MkdirTemp("", "probe-demo-")
	if err != nil {
		return out, err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(work)) }()

	server := filepath.Join(work, "server")
	if err := build(root, "./cmd/probe", filepath.Join(work, "probe")); err != nil {
		return out, err
	}
	if err := build("../server", ".", server); err != nil {
		return out, err
	}

	b, err := os.ReadFile(workflowFile)
	if err != nil {
		return out, err
	}
	fixed := string(b)
	draft, err := misspell(fixed)
	if err != nil {
		return out, err
	}

	stop, err := serve(server, work)
	if err != nil {
		return out, err
	}
	defer stop()

	for _, c := range []struct {
		workflow, command string
		output            *string
	}{
		{draft, checkCommand, &out.checkDraft},
		{fixed, checkCommand, &out.checkFixed},
		{fixed, runCommand, &out.run},
		{fixed, refusedCommand, &out.refused},
	} {
		if err := os.WriteFile(filepath.Join(work, "signup.yml"), []byte(c.workflow), 0o644); err != nil {
			return out, err
		}
		if *c.output, err = capture(c.command, work); err != nil {
			return out, fmt.Errorf("%s: %w", c.command, err)
		}
	}
	return out, nil
}

// build builds the package pkg of the module in dir as the file bin.
func build(dir, pkg, bin string) error {
	cmd := exec.Command("go", "build", "-o", bin, pkg)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build %s in %s: %w", pkg, dir, err)
	}
	return nil
}

// misspell returns workflow with the mistakes of the draft.
func misspell(workflow string) (string, error) {
	for _, m := range mistakes {
		if !strings.Contains(workflow, m.right) {
			return "", fmt.Errorf("signup.yml no longer has %q to get wrong", m.right)
		}
		workflow = strings.Replace(workflow, m.right, m.wrong, 1)
	}
	return workflow, nil
}

// serve starts the sign-up service, with its database in work, and returns
// what stops it.
func serve(server, work string) (stop func(), err error) {
	cmd := exec.Command(server, "-db", filepath.Join(work, "app.db"))
	cmd.Dir = work
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	select {
	case <-exited:
		// Most likely the port is taken, and the commands would then talk to
		// whatever has it and query a database that it does not write to.
		return nil, errors.New("the sign-up service did not start; is 127.0.0.1:8080 in use?")
	case <-time.After(time.Second):
	}
	return func() {
		_ = cmd.Process.Kill()
		<-exited
	}, nil
}

// capture runs command in dir, where probe is, in a terminal as wide as the
// one of the picture, and returns what it printed. How the command exits is
// not told, as those that find mistakes or are refused fail.
func capture(command, dir string) (string, error) {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	tty, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 40, Cols: cols})
	if err != nil {
		return "", err
	}
	defer func() { _ = tty.Close() }()
	b, err := io.ReadAll(tty)
	// Linux tells the end of what a terminal has to read as EIO.
	if err != nil && !errors.Is(err, syscall.EIO) {
		return "", err
	}
	var exit *exec.ExitError
	if err := cmd.Wait(); err != nil && !errors.As(err, &exit) {
		return "", err
	}
	return string(b), nil
}

// draw returns the picture of the demo, with captions above its scenes.
func draw(captions [3]string, out outputs) (*picture, error) {
	p := &picture{total: 30 * time.Second}
	for _, s := range []struct {
		start, end time.Duration
		caption    string
		steps      []step
	}{
		{0, 9500 * time.Millisecond, captions[0], []step{
			command(checkCommand), output(out.checkDraft),
		}},
		{9500 * time.Millisecond, 20500 * time.Millisecond, captions[1], []step{
			command(checkCommand), output(out.checkFixed), command(runCommand), output(out.run),
		}},
		{20500 * time.Millisecond, 30 * time.Second, captions[2], []step{
			command(refusedCommand), output(out.refused),
		}},
	} {
		if err := p.scene(s.start, s.end, s.caption, s.steps); err != nil {
			return nil, err
		}
	}
	return p, nil
}
