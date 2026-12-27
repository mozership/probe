package serve

import (
	"context"
	"time"
)

// onSchedule starts a run of w at each time its schedule matches, until ctx
// is done.
func (s *Server) onSchedule(ctx context.Context, name string, w *Workflow) {
	for {
		now := s.now()
		next, ok := w.schedule.Next(now)
		if !ok {
			s.log.Error("the schedule never comes", "workflow", name, "schedule", w.Schedule)
			return
		}
		timer := time.NewTimer(next.Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			s.trigger(name, w)
		}
	}
}

// Waits of a loop whose runs did not pass, doubled from the first up to the
// last for each such run in a row, so that a workflow whose target is down,
// or that cannot run, is not started again and again at once.
const (
	firstBackoff = time.Second
	lastBackoff  = time.Minute
)

// loop runs w, and again once the run is over and Interval has passed,
// until ctx is done.
func (s *Server) loop(ctx context.Context, name string, w *Workflow) {
	var backoff time.Duration
	for ctx.Err() == nil {
		wait := w.Interval.Duration
		if done, ok := s.trigger(name, w); ok {
			select {
			case o := <-done:
				if o.run.Status != StatusPassed || (o.items > 0 && o.handled == 0) || (len(w.State) > 0 && !o.stateSettled) {
					backoff = min(max(2*backoff, firstBackoff), lastBackoff)
					wait = max(wait, backoff)
				} else {
					backoff = 0
				}
			case <-ctx.Done():
				return
			}
		} else {
			wait = max(wait, firstBackoff)
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
}

// outcome is how a run of a workflow started by its schedule or loop went:
// the run, the outputs it gave, how many items it gave, and how many of
// them were handled.
type outcome struct {
	run            Run
	outputs        map[string]any
	items, handled int
	// stateSettled is whether the state of the run was saved, or the run
	// had nothing to save and no item to move past.
	stateSettled bool
}

// trigger starts a run of w unless one is going or waiting for a worker,
// as the log then says. It returns what has the outcome once the run is
// over, with the items it gave handled, and whether it started one. A run
// waiting for a worker when serve is stopped is not run, and nothing is
// sent.
func (s *Server) trigger(name string, w *Workflow) (<-chan outcome, bool) {
	if s.isStopping() {
		return nil, false
	}
	if !s.busy[name].CompareAndSwap(false, true) {
		s.log.Warn("run skipped: the run before it is still going", "workflow", name)
		return nil, false
	}
	done := make(chan outcome, 1)
	s.wg.Go(func() {
		r, outputs, items, ok := s.runSource(name, w)
		if !ok {
			s.busy[name].Store(false)
			return
		}
		o := outcome{run: r, outputs: outputs, items: len(items), handled: s.forEach(w.ForEach, r, items)}
		if len(w.State) > 0 && r.ID != "" {
			o.stateSettled = s.keepState(name, w, o)
		}
		// No longer busy before the loop is told, so that the run it starts
		// next is not skipped.
		s.busy[name].Store(false)
		done <- o
	})
	return done, true
}

// runSource runs w, with the state it keeps as vars, and returns the run
// with the outputs and the items it gave, read once it is over, as its
// for_each and its state read them, once the run is logged. A run that
// passed but gave no list of items is logged as an error; so is one whose
// state cannot be read, which is not run.
func (s *Server) runSource(name string, w *Workflow) (Run, map[string]any, []map[string]any, bool) {
	state, err := readState(s.statePath(name), w.State)
	if err != nil {
		s.log.Error("run skipped: the state cannot be read", "workflow", name, "error", err.Error())
		return Run{Status: StatusError}, nil, nil, true
	}
	var outputs map[string]any
	var items []map[string]any
	r, ok := s.run(name, w, state, func(r *Run) {
		if r.Status != StatusPassed || (w.ForEach == nil && len(w.State) == 0) {
			return
		}
		var err error
		if outputs, err = readOutputs(r.ReportPath()); err == nil && w.ForEach != nil {
			items, err = itemsOf(outputs, w.ForEach.Items)
		}
		if err != nil {
			r.Status, r.Err = StatusError, err
		}
	})
	return r, outputs, items, ok
}
