package serve

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/mozership/probe/internal/mask"
)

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
