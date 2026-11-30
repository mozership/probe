package expr

import (
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/mozership/probe/internal/jsonutil"
	"github.com/mozership/probe/internal/textfile"
)

func matchJSON(params ...any) (any, error) {
	src, target, err := objectPair("match_json", params)
	if err != nil {
		return false, err
	}
	ok, err := jsonutil.Match(src, target)
	if err != nil {
		return false, fmt.Errorf("match_json: %w", err)
	}
	return ok, nil
}

func diffJSON(params ...any) (any, error) {
	src, target, err := objectPair("diff_json", params)
	if err != nil {
		return nil, err
	}
	diff, err := jsonutil.Diff(src, target)
	if err != nil {
		return nil, fmt.Errorf("diff_json: %w", err)
	}
	return diff, nil
}

func randomInt(params ...any) (any, error) {
	n, err := intParam("random_int", params)
	if err != nil {
		return nil, err
	}
	if n <= 0 {
		return nil, fmt.Errorf("random_int parameter must be positive")
	}
	return rand.IntN(n), nil
}

func randomStr(params ...any) (any, error) {
	length, err := intParam("random_str", params)
	if err != nil {
		return nil, err
	}
	if length <= 0 {
		return nil, fmt.Errorf("random_str parameter must be positive")
	}
	if length > 1000000 {
		return nil, fmt.Errorf("random_str parameter must be <= 1000000")
	}

	const charset = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, length)
	for i := range b {
		b[i] = charset[rand.IntN(len(charset))]
	}

	return string(b), nil
}

func unixtime(params ...any) (any, error) {
	if len(params) != 0 {
		return nil, fmt.Errorf("unixtime takes no parameters")
	}
	return time.Now().Unix(), nil
}

func parseFloat(params ...any) (any, error) {
	s, err := stringParam("parse_float", params)
	if err != nil {
		return nil, err
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, fmt.Errorf("parse_float error: %w", err)
	}
	return f, nil
}

func parseInt(params ...any) (any, error) {
	if err := exactly("parse_int", 1, params); err != nil {
		return nil, err
	}

	switch v := params[0].(type) {
	case string:
		i, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("parse_int error: %w", err)
		}
		return i, nil
	case int:
		return int64(v), nil
	case int64:
		return v, nil
	case uint64:
		return int64(v), nil
	case float64:
		return int64(v), nil
	default:
		return nil, fmt.Errorf("parse_int parameter must be a string or number, got %T", v)
	}
}

func encodeBase64(params ...any) (any, error) {
	s, err := boundedStringParam("encode_base64", params)
	if err != nil {
		return nil, err
	}
	return base64.StdEncoding.EncodeToString([]byte(s)), nil
}

func parseJSON(params ...any) (any, error) {
	s, err := boundedStringParam("parse_json", params)
	if err != nil {
		return nil, err
	}
	v, err := jsonutil.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("parse_json: %w", err)
	}
	return v, nil
}

func decodeBase64(params ...any) (any, error) {
	s, err := boundedStringParam("decode_base64", params)
	if err != nil {
		return nil, err
	}
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode_base64 error: %w", err)
	}
	return string(decoded), nil
}

func fileContent(params ...any) (any, error) {
	if err := exactly("file", 1, params); err != nil {
		return nil, err
	}
	path, ok := params[0].(string)
	if !ok || path == "" {
		return nil, fmt.Errorf("file parameter must be a path")
	}
	return readFile(path)
}

func lines(params ...any) (any, error) {
	s, err := stringParam("lines", params)
	if err != nil {
		return nil, err
	}
	return textfile.Lines(s), nil
}

func (e *Expr) templateFunc(env any) func(params ...any) (any, error) {
	return func(params ...any) (any, error) {
		s, err := boundedStringParam("template", params)
		if err != nil {
			return nil, err
		}
		if e.depth >= maxTemplateDepth {
			return nil, fmt.Errorf("template calls nest deeper than %d", maxTemplateDepth)
		}
		if e.BeforeTemplate != nil {
			if err := e.BeforeTemplate(s); err != nil {
				return nil, err
			}
		}
		expanded := e.expanded
		if expanded == nil {
			expanded = &atomic.Int64{}
		}
		// The templates in s are evaluated against the same
		// environment as the expression that calls template.
		nested := &Expr{BeforeTemplate: e.BeforeTemplate, depth: e.depth + 1, expanded: expanded, maxOutput: maxStringLength}
		out, err := nested.EvalTemplate(s, env)
		if err != nil {
			return nil, err
		}
		if expanded.Add(int64(len(out))) > maxTemplateOutput {
			return nil, fmt.Errorf("template calls expand more than %d chars in all", maxTemplateOutput)
		}
		return out, nil
	}
}

// exactly refuses params unless there are n of them, naming fn.
func exactly(fn string, n int, params []any) error {
	if len(params) == n {
		return nil
	}
	if n == 1 {
		return fmt.Errorf("%s requires exactly 1 parameter", fn)
	}
	return fmt.Errorf("%s requires exactly %d parameters", fn, n)
}

// objectPair returns the two objects that fn is given.
func objectPair(fn string, params []any) (map[string]any, map[string]any, error) {
	if err := exactly(fn, 2, params); err != nil {
		return nil, nil, err
	}
	a, ok1 := params[0].(map[string]any)
	b, ok2 := params[1].(map[string]any)
	if !ok1 || !ok2 {
		return nil, nil, fmt.Errorf("%s parameters must be objects", fn)
	}
	return a, b, nil
}

// intParam returns the one integer that fn is given. A float, as a number
// read from JSON is, is truncated.
func intParam(fn string, params []any) (int, error) {
	if err := exactly(fn, 1, params); err != nil {
		return 0, err
	}
	switch v := params[0].(type) {
	case int:
		return v, nil
	case float64:
		return int(v), nil
	default:
		return 0, fmt.Errorf("%s parameter must be an integer", fn)
	}
}

// stringParam returns the one string that fn is given.
func stringParam(fn string, params []any) (string, error) {
	if err := exactly(fn, 1, params); err != nil {
		return "", err
	}
	s, ok := params[0].(string)
	if !ok {
		return "", fmt.Errorf("%s parameter must be a string", fn)
	}
	return s, nil
}

// boundedStringParam returns the one string that fn is given, refusing one
// longer than maxStringLength.
func boundedStringParam(fn string, params []any) (string, error) {
	s, err := stringParam(fn, params)
	if err != nil {
		return "", err
	}
	if len(s) > maxStringLength {
		return "", fmt.Errorf("%s parameter exceeds maximum length (%d chars)", fn, maxStringLength)
	}
	return s, nil
}
