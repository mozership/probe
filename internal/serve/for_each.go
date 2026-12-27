package serve

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
)

// forEach handles each of items, the items r gave, as f says: at most
// f.Concurrency at once, each by a run of f.Workflow and then of
// f.OnSuccess or f.OnFailure, with the item as its vars. It returns once
// each item started is handled, with how many were; once serve is stopped,
// no item starts.
func (s *Server) forEach(f *ForEach, r Run, items []map[string]any) int {
	if f == nil || len(items) == 0 {
		return 0
	}
	slots := make(chan struct{}, f.Concurrency)
	var wg sync.WaitGroup
	var handled atomic.Int64
	for i, item := range items {
		select {
		case slots <- struct{}{}:
		case <-s.stopping:
		}
		if s.isStopping() {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if s.handle(f, r, i, item) {
				handled.Add(1)
			}
		})
	}
	wg.Wait()
	return int(handled.Load())
}

// handle runs f.Workflow for item, the item of index i that r gave, and
// then f.OnSuccess or f.OnFailure as it passed or not. It reports whether
// the item was handled: its run passed and so did its OnSuccess, or it
// failed and its OnFailure passed. An item whose vars cannot be given as
// they are is not run, and is logged as an error.
func (s *Server) handle(f *ForEach, from Run, i int, item map[string]any) bool {
	tag := []any{"from", from.ID, "item", i}
	if err := checkItem(item); err != nil {
		s.log.Error("item skipped", append(tag, "workflow", f.Workflow, "error", err.Error())...)
		return false
	}
	r, ok := s.run(f.Workflow, s.config.Workflows[f.Workflow], item, nil, tag...)
	if !ok {
		return false
	}
	next := f.OnFailure
	if r.Status == StatusPassed {
		next = f.OnSuccess
	}
	if next == "" {
		return r.Status == StatusPassed
	}
	after, ok := s.run(next, s.config.Workflows[next], item, nil, append(tag, "for", r.ID)...)
	return ok && after.Status == StatusPassed
}

// checkItem returns why the vars of item cannot be given to its runs as it
// holds them: a key that --vars-file refuses, or a key or a value the report
// masked, as it holds a secret or a credential.
func checkItem(item map[string]any) error {
	seen := map[string]bool{}
	for key, v := range item {
		name := strings.TrimSpace(key)
		if name == "" {
			return errors.New("a key of the item is empty, which no var can be named")
		}
		if seen[name] {
			return fmt.Errorf("the item has the key %s twice, once the white space around them is left out", name)
		}
		seen[name] = true
		if masked(key) || masked(v) {
			return fmt.Errorf("%s holds a secret or a credential, which the report masks, so the run would be given what hides it", key)
		}
	}
	return nil
}

// itemsOf returns the items of a run from its outputs: the output key, a
// list of objects.
func itemsOf(outputs map[string]any, key string) ([]map[string]any, error) {
	v, ok := outputs[key]
	if !ok {
		return nil, fmt.Errorf("the run gives no output %s, which for_each reads the items from", key)
	}
	list, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("output %s is to be a list of objects, the items, not %T", key, v)
	}
	items := make([]map[string]any, len(list))
	for i, e := range list {
		item, ok := e.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("item %d of output %s is to be an object, whose keys are the vars of its runs, not %T", i, key, e)
		}
		items[i] = item
	}
	return items, nil
}
