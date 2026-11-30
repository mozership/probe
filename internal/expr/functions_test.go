package expr

import (
	"fmt"
	"strings"
	"testing"
)

// Each function refuses parameters of the wrong number or type with an
// error that names it.
func TestFunctionsRefuseParameters(t *testing.T) {
	long := strings.Repeat("a", maxStringLength+1)
	template := (&Expr{}).templateFunc(nil)
	tests := []struct {
		name   string
		fn     func(...any) (any, error)
		params []any
		want   string
	}{
		{"match_json of one", matchJSON, []any{map[string]any{}}, "match_json requires exactly 2 parameters"},
		{"match_json of a string", matchJSON, []any{map[string]any{}, "a"}, "match_json parameters must be objects"},
		{"match_json of two strings", matchJSON, []any{"a", "b"}, "match_json parameters must be objects"},
		{"diff_json of three", diffJSON, []any{map[string]any{}, map[string]any{}, map[string]any{}}, "diff_json requires exactly 2 parameters"},
		{"diff_json of a string", diffJSON, []any{"a", map[string]any{}}, "diff_json parameters must be objects"},
		{"random_int of none", randomInt, nil, "random_int requires exactly 1 parameter"},
		{"random_int of a string", randomInt, []any{"1"}, "random_int parameter must be an integer"},
		{"random_int of an int64", randomInt, []any{int64(1)}, "random_int parameter must be an integer"},
		{"random_int of zero", randomInt, []any{0}, "random_int parameter must be positive"},
		{"random_str of two", randomStr, []any{1, 2}, "random_str requires exactly 1 parameter"},
		{"random_str of a string", randomStr, []any{"1"}, "random_str parameter must be an integer"},
		{"random_str of a negative float", randomStr, []any{-1.0}, "random_str parameter must be positive"},
		{"random_str too long", randomStr, []any{1000001}, "random_str parameter must be <= 1000000"},
		{"unixtime of one", unixtime, []any{1}, "unixtime takes no parameters"},
		{"parse_float of none", parseFloat, nil, "parse_float requires exactly 1 parameter"},
		{"parse_float of a number", parseFloat, []any{1.0}, "parse_float parameter must be a string"},
		{"parse_int of none", parseInt, nil, "parse_int requires exactly 1 parameter"},
		{"parse_int of a bool", parseInt, []any{true}, "parse_int parameter must be a string or number, got bool"},
		{"encode_base64 of none", encodeBase64, nil, "encode_base64 requires exactly 1 parameter"},
		{"encode_base64 of a number", encodeBase64, []any{1}, "encode_base64 parameter must be a string"},
		{"encode_base64 too long", encodeBase64, []any{long}, fmt.Sprintf("encode_base64 parameter exceeds maximum length (%d chars)", maxStringLength)},
		{"parse_json of none", parseJSON, nil, "parse_json requires exactly 1 parameter"},
		{"parse_json of a number", parseJSON, []any{1}, "parse_json parameter must be a string"},
		{"parse_json too long", parseJSON, []any{long}, fmt.Sprintf("parse_json parameter exceeds maximum length (%d chars)", maxStringLength)},
		{"decode_base64 of none", decodeBase64, nil, "decode_base64 requires exactly 1 parameter"},
		{"decode_base64 of a number", decodeBase64, []any{1}, "decode_base64 parameter must be a string"},
		{"decode_base64 too long", decodeBase64, []any{long}, fmt.Sprintf("decode_base64 parameter exceeds maximum length (%d chars)", maxStringLength)},
		{"file of none", fileContent, nil, "file requires exactly 1 parameter"},
		{"file of a number", fileContent, []any{1}, "file parameter must be a path"},
		{"file of an empty path", fileContent, []any{""}, "file parameter must be a path"},
		{"lines of none", lines, nil, "lines requires exactly 1 parameter"},
		{"lines of a number", lines, []any{1}, "lines parameter must be a string"},
		{"template of none", template, nil, "template requires exactly 1 parameter"},
		{"template of a number", template, []any{1}, "template parameter must be a string"},
		{"template too long", template, []any{long}, fmt.Sprintf("template parameter exceeds maximum length (%d chars)", maxStringLength)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.fn(tt.params...); err == nil || err.Error() != tt.want {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
		})
	}
}
