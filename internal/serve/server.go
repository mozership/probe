package serve

import (
	"context"
	"log/slog"
	"maps"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// Server runs the workflows of a Config.
type Server struct {
	config *Config
	runner *runner
	log    *slog.Logger
	// workers holds a token for each run going, up to Config.Workers.
	workers chan struct{}
	// busy is whether each workflow has a run going, or waiting for a
	// worker, by its name.
	busy map[string]*atomic.Bool
	// stopping is closed once serve is stopped, as no run starts from then.
	stopping chan struct{}
	stopOnce sync.Once
	// runsCtx is done, by endRuns, once the runs going are to end: serve
	// has waited the grace for them.
	runsCtx context.Context
	endRuns context.CancelFunc
	// wg waits for the runs started, each with its items and its state.
	wg sync.WaitGroup
	// now is the time a schedule is matched against, time.Now but in tests.
	now func() time.Time
}

// New returns a Server of c, whose runs are processes of exe, the probe
// command, and which logs each run to log, each line with the name of c as
// serve.
func New(c *Config, exe string, log *slog.Logger) *Server {
	runsCtx, endRuns := context.WithCancel(context.Background())
	s := &Server{
		config:   c,
		runner:   &runner{exe: exe, results: c.Results.Dir, dir: c.dir},
		log:      log.With("serve", c.Name),
		workers:  make(chan struct{}, c.Workers),
		busy:     make(map[string]*atomic.Bool, len(c.Workflows)),
		stopping: make(chan struct{}),
		now:      time.Now,
		runsCtx:  runsCtx,
		endRuns:  endRuns,
	}
	for name := range c.Workflows {
		s.busy[name] = new(atomic.Bool)
	}
	return s
}

// Warn logs warnings, such as those Load returns, as lines of the log of s.
func (s *Server) Warn(warnings ...string) {
	for _, w := range warnings {
		s.log.Warn(w)
	}
}

// Serve starts the workflows that have a schedule or loop, and runs them
// until ctx is done. It then starts no run, waits Config.Grace for those
// going, ends those still going with SIGTERM, and returns once each is
// over.
func (s *Server) Serve(ctx context.Context) {
	attrs := []any{"workflows", slices.Sorted(maps.Keys(s.config.Workflows)), "workers", s.config.Workers, "results", s.config.Results.Dir}
	if s.config.Description != "" {
		attrs = append(attrs, "description", s.config.Description)
	}
	s.log.Info("serving", attrs...)
	var triggers sync.WaitGroup
	for _, name := range slices.Sorted(maps.Keys(s.config.Workflows)) {
		w := s.config.Workflows[name]
		switch {
		case w.schedule != nil:
			triggers.Go(func() { s.runOnSchedule(ctx, name, w) })
		case w.Loop:
			triggers.Go(func() { s.runInLoop(ctx, name, w) })
		}
	}
	if s.config.Results.Keep.Duration > 0 {
		triggers.Go(func() { s.pruneLoop(ctx) })
	}

	<-ctx.Done()
	s.stopOnce.Do(func() { close(s.stopping) })
	triggers.Wait()
	s.log.Info("stopping", "grace", s.config.Grace.String())
	s.waitForRuns()
	s.log.Info("stopped")
}

// waitForRuns waits Config.Grace for the runs going, then ends those still
// going, and returns once each is over.
func (s *Server) waitForRuns() {
	defer s.endRuns()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(s.config.Grace.Duration):
		s.endRuns()
		<-done
	}
}

// Abort kills the runs going at once, and any that would start, as a second
// signal to serve does.
func (s *Server) Abort() {
	s.runner.killAll()
	s.endRuns()
}

// isStopping reports whether serve is stopped, and so starts no run.
func (s *Server) isStopping() bool {
	select {
	case <-s.stopping:
		return true
	default:
		return false
	}
}

// runOnWorker runs w with vars once a worker is free, and returns how the run
// went. stopping is true when w was not run, as serve was stopped before a
// worker was free; it is false for a run that was started, even one that could
// not run or that the stop ended.
func (s *Server) runOnWorker(name string, w *Workflow, vars map[string]any) (r Run, stopping bool) {
	select {
	case s.workers <- struct{}{}:
	case <-s.stopping:
		return Run{}, true
	}
	defer func() { <-s.workers }()
	// A worker may come free as serve is stopped, and select takes either.
	if s.isStopping() {
		return Run{}, true
	}
	return s.runWithTimeout(name, w, vars), false
}

// runWithTimeout runs w with vars, within its timeout, and returns how it
// went.
func (s *Server) runWithTimeout(name string, w *Workflow, vars map[string]any) Run {
	ctx := s.runsCtx
	if w.Timeout.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, w.Timeout.Duration)
		defer cancel()
	}
	return s.runner.start(ctx, name, w, vars)
}

// logRun writes a line of the log for r, with tag, which tells the item a
// run was for. The report is told only when the run wrote one, which a run
// ended before its jobs were over did not.
func (s *Server) logRun(r Run, tag ...any) {
	attrs := append([]any{
		"workflow", r.Workflow,
		"run", r.ID,
	}, tag...)
	attrs = append(attrs,
		"status", r.Status,
		"exit_status", r.ExitStatus,
		"started_at", r.StartedAt,
		"finished_at", r.FinishedAt,
		"duration_ms", r.FinishedAt.Sub(r.StartedAt).Milliseconds(),
	)
	if _, err := os.Stat(r.ReportPath()); err == nil {
		attrs = append(attrs, "report", r.ReportPath())
	}
	attrs = append(attrs, "output", r.OutputPath())
	if r.Err != nil {
		attrs = append(attrs, "error", r.Err.Error())
	}
	level := slog.LevelInfo
	if r.Status != StatusPassed {
		level = slog.LevelError
	}
	s.log.Log(context.Background(), level, "run", attrs...)
}
