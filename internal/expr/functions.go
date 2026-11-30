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
	if len(params) != 2 {
		return false, fmt.Errorf("match_json requires exactly 2 parameters")
	}
	src, ok1 := params[0].(map[string]any)
	target, ok2 := params[1].(map[string]any)
	if !ok1 || !ok2 {
		return false, fmt.Errorf("match_json parameters must be objects")
	}
	ok, err := jsonutil.Match(src, target)
	if err != nil {
		return false, fmt.Errorf("match_json: %w", err)
	}
	return ok, nil
}

func diffJSON(params ...any) (any, error) {
	if len(params) != 2 {
		return nil, fmt.Errorf("diff_json requires exactly 2 parameters")
	}
	src, ok1 := params[0].(map[string]any)
	target, ok2 := params[1].(map[string]any)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("diff_json parameters must be objects")
	}
	diff, err := jsonutil.Diff(src, target)
	if err != nil {
		return nil, fmt.Errorf("diff_json: %w", err)
	}
	return diff, nil
}

func randomInt(params ...any) (any, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("random_int requires exactly 1 parameter")
	}
	n, ok := params[0].(int)
	if !ok {
		// Try to convert float64 to int (common in JSON/expr)
		if f, ok := params[0].(float64); ok {
			n = int(f)
		} else {
			return nil, fmt.Errorf("random_int parameter must be an integer")
		}
	}
	if n <= 0 {
		return nil, fmt.Errorf("random_int parameter must be positive")
	}
	return rand.IntN(n), nil
}

func randomStr(params ...any) (any, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("random_str requires exactly 1 parameter")
	}
	length, ok := params[0].(int)
	if !ok {
		// Try to convert float64 to int (common in JSON/expr)
		if f, ok := params[0].(float64); ok {
			length = int(f)
		} else {
			return nil, fmt.Errorf("random_str parameter must be an integer")
		}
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
	if len(params) != 1 {
		return nil, fmt.Errorf("parse_float requires exactly 1 parameter")
	}
	s, ok := params[0].(string)
	if !ok {
		return nil, fmt.Errorf("parse_float parameter must be a string")
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil, fmt.Errorf("parse_float error: %w", err)
	}
	return f, nil
}

func parseInt(params ...any) (any, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("parse_int requires exactly 1 parameter")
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
	if len(params) != 1 {
		return nil, fmt.Errorf("encode_base64 requires exactly 1 parameter")
	}
	s, ok := params[0].(string)
	if !ok {
		return nil, fmt.Errorf("encode_base64 parameter must be a string")
	}
	if len(s) > maxStringLength {
		return nil, fmt.Errorf("encode_base64 parameter exceeds maximum length (%d chars)", maxStringLength)
	}
	return base64.StdEncoding.EncodeToString([]byte(s)), nil
}

func parseJSON(params ...any) (any, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("parse_json requires exactly 1 parameter")
	}
	s, ok := params[0].(string)
	if !ok {
		return nil, fmt.Errorf("parse_json parameter must be a string")
	}
	if len(s) > maxStringLength {
		return nil, fmt.Errorf("parse_json parameter exceeds maximum length (%d chars)", maxStringLength)
	}
	v, err := jsonutil.Parse(s)
	if err != nil {
		return nil, fmt.Errorf("parse_json: %w", err)
	}
	return v, nil
}

func decodeBase64(params ...any) (any, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("decode_base64 requires exactly 1 parameter")
	}
	s, ok := params[0].(string)
	if !ok {
		return nil, fmt.Errorf("decode_base64 parameter must be a string")
	}
	if len(s) > maxStringLength {
		return nil, fmt.Errorf("decode_base64 parameter exceeds maximum length (%d chars)", maxStringLength)
	}
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode_base64 error: %w", err)
	}
	return string(decoded), nil
}

func fileContent(params ...any) (any, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("file requires exactly 1 parameter")
	}
	path, ok := params[0].(string)
	if !ok || path == "" {
		return nil, fmt.Errorf("file parameter must be a path")
	}
	return readFile(path)
}

func lines(params ...any) (any, error) {
	if len(params) != 1 {
		return nil, fmt.Errorf("lines requires exactly 1 parameter")
	}
	s, ok := params[0].(string)
	if !ok {
		return nil, fmt.Errorf("lines parameter must be a string")
	}
	return textfile.Lines(s), nil
}

func (e *Expr) templateFunc(env any) func(params ...any) (any, error) {
	return func(params ...any) (any, error) {
		if len(params) != 1 {
			return nil, fmt.Errorf("template requires exactly 1 parameter")
		}
		s, ok := params[0].(string)
		if !ok {
			return nil, fmt.Errorf("template parameter must be a string")
		}
		if len(s) > maxStringLength {
			return nil, fmt.Errorf("template parameter exceeds maximum length (%d chars)", maxStringLength)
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
