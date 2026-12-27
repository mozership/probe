package serve

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/mozership/probe/internal/mask"
)

// readOutputsAndItems reads what the run r of w gave, from its report: its
// outputs, when w keeps a state or has a for_each, and the items of its
// for_each among them.
func readOutputsAndItems(r Run, w *Workflow) (outputs map[string]any, items []map[string]any, err error) {
	if w.ForEach == nil && len(w.State) == 0 {
		return nil, nil, nil
	}
	outputs, err = readOutputs(r.ReportPath())
	if err != nil || w.ForEach == nil {
		return outputs, nil, err
	}
	items, err = itemsOf(outputs, w.ForEach.Items)
	return outputs, items, err
}

// readOutputs reads the outputs of a run from its json report at path,
// with numbers as they are written.
func readOutputs(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the outputs are not read: %w", err)
	}
	var report struct {
		Outputs map[string]any `json:"outputs"`
	}
	if err := decodeJSON(data, &report); err != nil {
		return nil, fmt.Errorf("the outputs are not read: %s: %w", path, err)
	}
	return report.Outputs, nil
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

// decodeJSON decodes data into v, with numbers as they are written, so that
// a large integer, such as the ID a cursor holds, is not rounded.
func decodeJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec.Decode(v)
}

// masked reports whether v, a value read from a report, holds a secret or
// a credential the report masked.
func masked(v any) bool {
	switch val := v.(type) {
	case string:
		return mask.Hides(val)
	case map[string]any:
		for k, e := range val {
			if masked(k) || masked(e) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(val, masked)
	}
	return false
}
