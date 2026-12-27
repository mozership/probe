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
	// runs ends the runs going, once serve has waited the grace for them.
	runs    context.Context
	endRuns context.CancelFunc
	wg      sync.WaitGroup
	// now is the time a schedule is matched against, time.Now but in tests.
	now func() time.Time
}

// New returns a Server of c, whose runs are processes of exe, the probe
// command, and which logs each run to log, each line with the name of c as
// serve.
func New(c *Config, exe string, log *slog.Logger) *Server {
	runs, endRuns := context.WithCancel(context.Background())
	s := &Server{
		config:   c,
		runner:   &runner{exe: exe, results: c.Results.Dir, dir: c.dir},
		log:      log.With("serve", c.Name),
		workers:  make(chan struct{}, c.Workers),
		busy:     make(map[string]*atomic.Bool, len(c.Workflows)),
		stopping: make(chan struct{}),
		now:      time.Now,
		runs:     runs,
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
			triggers.Go(func() { s.onSchedule(ctx, name, w) })
		case w.Loop:
			triggers.Go(func() { s.loop(ctx, name, w) })
		}
	}
	if s.config.Results.Keep.Duration > 0 {
		triggers.Go(func() { s.pruneLoop(ctx) })
	}

	<-ctx.Done()
	s.stopOnce.Do(func() { close(s.stopping) })
	triggers.Wait()
	s.log.Info("stopping", "grace", s.config.Grace.String())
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
	s.endRuns()
	s.log.Info("stopped")
}

// Abort kills the runs going at once, and any that would start, as a second
// signal to serve does.
func (s *Server) Abort() {
	s.runner.killAll()
	s.endRuns()
}

func (s *Server) isStopping() bool {
	select {
	case <-s.stopping:
		return true
	default:
		return false
	}
}

// run runs w with vars once a worker is free, within its timeout, and logs
// the run with tag, after check has had its say on it. It reports whether
// the run started, which it does not once serve is stopped.
func (s *Server) run(name string, w *Workflow, vars map[string]any, check func(*Run), tag ...any) (Run, bool) {
	select {
	case s.workers <- struct{}{}:
	case <-s.stopping:
		return Run{}, false
	}
	if s.isStopping() {
		<-s.workers
		return Run{}, false
	}
	r := s.runOnce(name, w, vars)
	<-s.workers
	if check != nil {
		check(&r)
	}
	s.logRun(r, tag...)
	return r, true
}

// runOnce runs w with vars, within its timeout, and returns how it went.
func (s *Server) runOnce(name string, w *Workflow, vars map[string]any) Run {
	ctx := s.runs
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
