package jsonutil

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/mozership/probe/internal/scalar"
)

// Match compares two `map[string]any` objects strictly.
// All fields in `src` and `target` must match, including structure and values.
// It returns an error when `target` holds a "/regex/" string that does not
// compile.
func Match(src, target map[string]any) (bool, error) {
	m, err := newMatcher(target)
	if err != nil {
		return false, err
	}
	var diffs []string
	return m.deepMatch(src, target, &diffs, ""), nil
}

// Diff compares two `map[string]any` objects strictly and describes the
// first difference it finds, walking keys in sorted order so the same input
// always reports the same difference. It returns an error when `target`
// holds a "/regex/" string that does not compile.
func Diff(src, target map[string]any) (string, error) {
	m, err := newMatcher(target)
	if err != nil {
		return "", err
	}
	var diffs []string
	if match := m.deepMatch(src, target, &diffs, ""); match {
		return "No diff", nil
	}
	return strings.Join(diffs, "\n"), nil
}

// matcher holds the compiled "/regex/" patterns found in a target.
type matcher struct {
	patterns map[string]*regexp.Regexp
}

// newMatcher compiles every "/regex/" pattern in target up front, so an
// invalid pattern is reported whatever src holds, not only when the walk
// happens to reach it.
func newMatcher(target any) (*matcher, error) {
	m := &matcher{patterns: map[string]*regexp.Regexp{}}
	if err := m.compile(target, ""); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *matcher) compile(target any, path string) error {
	switch v := target.(type) {
	case map[string]any:
		for _, key := range slices.Sorted(maps.Keys(v)) {
			if err := m.compile(v[key], extendPath(path, key)); err != nil {
				return err
			}
		}
	case []any:
		for i, elem := range v {
			if err := m.compile(elem, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case string:
		pattern, ok := regexPattern(v)
		if !ok {
			return nil
		}
		if _, done := m.patterns[pattern]; done {
			return nil
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			return fmt.Errorf("invalid regex at key '%s': %w", path, err)
		}
		m.patterns[pattern] = re
	}
	return nil
}

// regexPattern returns the pattern of a "/regex/" string.
func regexPattern(s string) (string, bool) {
	if len(s) > 2 && s[0] == '/' && s[len(s)-1] == '/' {
		return s[1 : len(s)-1], true
	}
	return "", false
}

// extendPath constructs a new path for nested keys.
func extendPath(path, key string) string {
	if path == "" {
		return key
	}
	return fmt.Sprintf("%s.%s", path, key)
}

// deepMatch recursively compares `src` and `target`.
func (m *matcher) deepMatch(src, target any, diffs *[]string, path string) bool {
	switch targetVal := target.(type) {
	case map[string]any:
		return m.matchMap(src, targetVal, diffs, path)
	case []any:
		return m.matchSlice(src, targetVal, diffs, path)
	case int, int64, uint, uint64, float64:
		return matchNumber(src, target, diffs, path)
	case string:
		return m.matchString(src, targetVal, diffs, path)
	default:
		// Compare all other types directly
		if src != target {
			return differ(diffs, "Key '%s': Expected '%v', got '%v'", path, target, src)
		}
		return true
	}
}

// differ adds a difference to diffs and returns false, for a comparison to
// return.
func differ(diffs *[]string, format string, args ...any) bool {
	*diffs = append(*diffs, fmt.Sprintf(format, args...))
	return false
}

func (m *matcher) matchMap(src any, target map[string]any, diffs *[]string, path string) bool {
	srcMap, ok := src.(map[string]any)
	if !ok {
		return differ(diffs, "Key '%s': Expected a map, got %T", path, src)
	}
	// Check for missing or mismatched keys
	for _, key := range slices.Sorted(maps.Keys(target)) {
		newPath := extendPath(path, key)
		srcValue, exists := srcMap[key]
		if !exists {
			return differ(diffs, "Key '%s': Missing in source", newPath)
		}
		if !m.deepMatch(srcValue, target[key], diffs, newPath) {
			return false
		}
	}
	// Check for extra keys in src
	for _, key := range slices.Sorted(maps.Keys(srcMap)) {
		if _, exists := target[key]; !exists {
			return differ(diffs, "Key '%s': Extra field in source", extendPath(path, key))
		}
	}
	return true
}

func (m *matcher) matchSlice(src any, target []any, diffs *[]string, path string) bool {
	srcSlice, ok := src.([]any)
	if !ok {
		return differ(diffs, "Key '%s': Expected a slice, got %T", path, src)
	}
	if len(srcSlice) != len(target) {
		return differ(diffs, "Key '%s': Slice length mismatch (expected %d, got %d)", path, len(target), len(srcSlice))
	}
	for i, targetElem := range target {
		if !m.deepMatch(srcSlice[i], targetElem, diffs, fmt.Sprintf("%s[%d]", path, i)) {
			return false
		}
	}
	return true
}

func matchNumber(src, target any, diffs *[]string, path string) bool {
	targetStr, ok := scalar.String(target)
	if !ok {
		return differ(diffs, "Key '%s': Expected number, got %T", path, target)
	}
	srcStr, ok := scalar.String(src)
	if !ok {
		return differ(diffs, "Key '%s': Expected %#v, got %#v", path, target, src)
	}
	if srcStr != targetStr {
		return differ(diffs, "Key '%s': Expected %s, got %s", path, targetStr, srcStr)
	}
	return true
}

// matchString compares src to a string, or to the pattern of a "/regex/"
// one, which a scalar of another type, such as a number, can match too.
func (m *matcher) matchString(src any, target string, diffs *[]string, path string) bool {
	if pattern, ok := regexPattern(target); ok {
		srcStr, ok := scalar.String(src)
		if !ok || !m.patterns[pattern].MatchString(srcStr) {
			return differ(diffs, "Key '%s': Regex mismatch (pattern: %s, value: %v)", path, pattern, srcStr)
		}
		return true
	}
	if srcStr, ok := src.(string); !ok || srcStr != target {
		return differ(diffs, "Key '%s': Expected '%s', got '%v'", path, target, src)
	}
	return true
}
