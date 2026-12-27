package serve

import (
	"context"
	"time"
)

// runOnSchedule starts a run of w at each time its schedule matches, until ctx
// is done.
func (s *Server) runOnSchedule(ctx context.Context, name string, w *Workflow) {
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
			s.startUnlessBusy(name, w)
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

// runInLoop runs w, and again once the run is over and Interval has passed,
// until ctx is done.
func (s *Server) runInLoop(ctx context.Context, name string, w *Workflow) {
	var backoff time.Duration
	for ctx.Err() == nil {
		wait := w.Interval.Duration
		if done, started := s.startUnlessBusy(name, w); started {
			select {
			case o := <-done:
				if o.needsBackoff(w) {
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
// the run, the outputs and the items it gave, and how many of the items were
// handled.
type outcome struct {
	run     Run
	outputs map[string]any
	items   []map[string]any
	handled int
	// stateSettled is whether the state of the run was saved, or the run
	// had nothing to save and no item to move past.
	stateSettled bool
}

// needsBackoff reports whether w, whose run went as o, is to wait longer
// before it runs again, as it would only do the same: the run did not pass,
// none of its items was handled, or its state was not saved.
func (o outcome) needsBackoff(w *Workflow) bool {
	switch {
	case o.run.Status != StatusPassed:
		return true
	case len(o.items) > 0 && o.handled == 0:
		return true
	default:
		return len(w.State) > 0 && !o.stateSettled
	}
}

// startUnlessBusy starts a run of w unless one is going or waiting for a
// worker, as the log then says, or serve is stopped. It returns whether it
// started one, and what has the outcome once the run is over and its items
// are handled. A run waiting for a worker when serve is stopped is not run,
// and nothing is sent.
func (s *Server) startUnlessBusy(name string, w *Workflow) (done <-chan outcome, started bool) {
	if s.isStopping() {
		return nil, false
	}
	if !s.busy[name].CompareAndSwap(false, true) {
		s.log.Warn("run skipped: the run before it is still going", "workflow", name)
		return nil, false
	}
	ended := make(chan outcome, 1)
	s.wg.Go(func() {
		o, stopping := s.runWithStateAndItems(name, w)
		// No longer busy before the loop is told, so that the run it starts
		// next is not skipped.
		s.busy[name].Store(false)
		if !stopping {
			ended <- o
		}
	})
	return ended, true
}

// runWithStateAndItems runs w with the state it keeps as vars, handles the
// items the run gave, and saves the state it gave. A run whose state cannot
// be read is not run, and is an outcome in error, for its loop to try again.
// stopping is true when w was not run, as serve is stopped.
func (s *Server) runWithStateAndItems(name string, w *Workflow) (o outcome, stopping bool) {
	state, err := readState(s.statePath(name), w.State)
	if err != nil {
		s.log.Error("run skipped: the state cannot be read", "workflow", name, "error", err.Error())
		return outcome{run: Run{Status: StatusError}}, false
	}
	o.run, stopping = s.runOnWorker(name, w, state)
	if stopping {
		return outcome{}, true
	}
	// The outputs are read as soon as the run is over: its report may be
	// pruned while its items are handled.
	if o.run.Status == StatusPassed {
		o.outputs, o.items, err = readOutputsAndItems(o.run, w)
		if err != nil {
			o.run.Status, o.run.Err = StatusError, err
		}
	}
	s.logRun(o.run)
	o.handled = s.handleItems(w.ForEach, o.run, o.items)
	if len(w.State) > 0 {
		o.stateSettled = s.saveState(name, w, o)
	}
	return o, false
}
