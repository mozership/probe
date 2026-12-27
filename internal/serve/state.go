package serve

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
)

// statePath returns the path of the file that keeps the state of the
// workflow name.
func (s *Server) statePath(name string) string {
	return filepath.Join(s.config.Results.Dir, name, "state.json")
}

// keepState saves the state of w that the run of o gave, once the run
// passed and every item it gave was handled, over what the run did not
// give. Otherwise the state is left as it was, for the next run to start
// from it and to give the items again. It reports whether the state is
// settled: saved, or left as it was by a run that gave neither the state
// nor items, as a source with nothing new does.
func (s *Server) keepState(name string, w *Workflow, o outcome) bool {
	attrs := []any{"workflow", name, "run", o.run.ID}
	kept := func(level slog.Level, reason string, more ...any) bool {
		s.log.Log(context.Background(), level, "state kept", append(append(attrs, "reason", reason), more...)...)
		return false
	}
	switch {
	case o.run.Status != StatusPassed:
		return kept(slog.LevelInfo, "the run did not pass")
	case o.handled < o.items:
		return kept(slog.LevelInfo, "not every item of the run was handled", "items", o.items, "handled", o.handled)
	}
	var given []string
	for _, key := range w.State {
		v, ok := o.outputs[key]
		if !ok || v == nil {
			continue
		}
		if masked(v) {
			return kept(slog.LevelError, "an output of the state holds a secret or a credential, which the report masks", "output", key)
		}
		given = append(given, key)
	}
	if len(given) == 0 {
		if o.items == 0 {
			kept(slog.LevelInfo, "the run gave none of the outputs of the state, nor items")
			return true
		}
		return kept(slog.LevelWarn, "the run gave items, but none of the outputs of the state", "state", w.State)
	}
	path := s.statePath(name)
	state, err := readState(path, w.State)
	if err != nil {
		return kept(slog.LevelError, "the state cannot be read", "error", err.Error())
	}
	if state == nil {
		state = map[string]any{}
	}
	for _, key := range given {
		state[key] = o.outputs[key]
	}
	if err := writeState(path, state); err != nil {
		return kept(slog.LevelError, "the state cannot be saved", "error", err.Error())
	}
	s.log.Info("state saved", append(attrs, "state", given)...)
	return true
}

// readState reads the state kept in the file at path, of the outputs names
// alone, as the state of a serve file that no longer names one leaves it
// out; nil when there is none yet. Numbers are kept as they are written.
func readState(path string, names []string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all map[string]any
	if err := decodeJSON(data, &all); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	state := make(map[string]any, len(names))
	for _, name := range names {
		if v, ok := all[name]; ok {
			state[name] = v
		}
	}
	return state, nil
}

// writeState writes state to the file at path, synced before it replaces
// the one there, so that neither a stop as it is written nor a power cut
// after leaves anything but the state before or this one. The file keeps
// the mode it has; a new one gets what the umask allows, as the reports
// beside it do.
func writeState(path string, state map[string]any) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".state.json.tmp"+hex.EncodeToString(suffix))
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return err
	}
	if info, serr := os.Stat(path); serr == nil {
		err = f.Chmod(info.Mode().Perm())
	}
	if err == nil {
		_, err = f.Write(append(data, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
