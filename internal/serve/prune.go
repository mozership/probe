package serve

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// pruneEvery is how often the runs older than Results.Keep are removed.
const pruneEvery = time.Hour

func (s *Server) pruneLoop(ctx context.Context) {
	for {
		s.prune(time.Now())
		select {
		case <-ctx.Done():
			return
		case <-time.After(pruneEvery):
		}
	}
}

// prune removes the runs that ended Keep before now: those not going whose
// report and output were last written before then. A directory whose name is not that
// of a run is left as it is.
func (s *Server) prune(now time.Time) {
	for name := range s.config.Workflows {
		dir := filepath.Join(s.config.Results.Dir, name)
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() || !isRunID(e.Name()) {
				continue
			}
			run := filepath.Join(dir, e.Name())
			if s.runner.running(run) || now.Sub(lastWritten(run)) < s.config.Results.Keep.Duration {
				continue
			}
			if err := os.RemoveAll(run); err != nil {
				s.log.Warn("a run could not be removed", "workflow", name, "run", e.Name(), "error", err.Error())
			}
		}
	}
}

// lastWritten returns when the run in dir, or what it holds, was last
// written to.
func lastWritten(dir string) time.Time {
	var last time.Time
	for _, p := range []string{dir, filepath.Join(dir, "report.json"), filepath.Join(dir, "output.log")} {
		if info, err := os.Stat(p); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

func isRunID(name string) bool {
	stamp, _, ok := strings.Cut(name, "-")
	if !ok {
		return false
	}
	_, err := time.Parse(runIDLayout, stamp)
	return err == nil
}
