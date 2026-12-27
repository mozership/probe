package mapping

import (
	"errors"
	"maps"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

type TestStruct struct {
	String         string            `map:"string"`
	Number         int               `map:"number"`
	SliceString    []string          `map:"slice_string"`
	SliceAnyString []string          `map:"slice_any_string"`
	SliceStruct    []TestEmbedStruct `map:"slice_struct"`
	Bool           bool              `map:"bool"`
	Bytes          []byte            `map:"bytes"`
	Required       string            `map:"required" validate:"required"`
	MapStrStr      map[string]string `map:"map_str_str"`
	EmbedStruct    TestEmbedStruct   `map:"embed_struct"`
	Nested1        TestNested1       `map:"nested1"`
}

type TestEmbedStruct struct {
	Name string `map:"name"`
}

type TestNested1 struct {
	Nested2 TestNested2 `map:"nested2"`
}

type TestNested2 struct {
	Nested3 TestNested3 `map:"nested3"`
}

type TestNested3 struct {
	Nested4 TestNested4 `map:"nested4"`
}

type TestNested4 struct {
	Nested5 []TestEmbedStruct `map:"nested5"`
}

func TestMapToStructByTags_Types(t *testing.T) {
	got := TestStruct{
		String: "hello, world!",
		MapStrStr: map[string]string{
			"foo":   "bar",
			"hello": "world",
		},
	}

	params := map[string]any{
		"string": "s-t-r-i-n-g",
		"number": 123,
		"slice_string": []string{
			"a-a-a",
			"b-b-b",
			"c-c-c",
		},
		"slice_any_string": []any{
			"a-a-a",
			"b-b-b",
			"c-c-c",
		},
		"slice_struct": []any{
			map[string]any{"name": "foo"},
			map[string]any{"name": "bar"},
		},
		"bool":     false,
		"bytes":    "b-y-t-e-s",
		"required": "required!",
		"map_str_str": map[string]any{
			"foo": "f-o-o",
			"bar": "b-a-r",
			"baz": "b-a-z",
		},
		"embed_struct": map[string]any{
			"name": "probe",
		},
	}

	expects := TestStruct{
		String: "s-t-r-i-n-g",
		Number: 123,
		SliceString: []string{
			"a-a-a",
			"b-b-b",
			"c-c-c",
		},
		SliceAnyString: []string{
			"a-a-a",
			"b-b-b",
			"c-c-c",
		},
		SliceStruct: []TestEmbedStruct{
			{Name: "foo"},
			{Name: "bar"},
		},
		Bool:     false,
		Bytes:    []byte("b-y-t-e-s"),
		Required: "required!",
		MapStrStr: map[string]string{
			"foo":   "f-o-o",
			"bar":   "b-a-r",
			"baz":   "b-a-z",
			"hello": "world",
		},
		EmbedStruct: TestEmbedStruct{
			Name: "probe",
		},
	}

	if err := MapToStructByTags(params, &got); err != nil {
		t.Errorf("MapToStructByTags error %s", err)
	}

	if !reflect.DeepEqual(got, expects) {
		t.Errorf("\nExpected:\n%#v\nGot:\n%#v", expects, got)
	}
}

func TestMapToStructByTags_Required(t *testing.T) {
	got := TestStruct{}
	params := map[string]any{"string": "yo"}
	err := MapToStructByTags(params, &got)

	if err.Error() != "required field 'required' is missing" {
		t.Errorf("MapToStructByTags error is wrong: %s", err)
	}
}

func TestMergeStringMaps(t *testing.T) {
	tests := []struct {
		name     string
		base     map[string]string
		over     map[string]any
		expected map[string]string
		wantErr  string
	}{
		{
			name:     "merge string values",
			base:     map[string]string{"a": "1", "b": "2"},
			over:     map[string]any{"b": "overridden", "c": "3"},
			expected: map[string]string{"a": "1", "b": "overridden", "c": "3"},
		},
		{
			name:     "write numbers and bools as text",
			base:     map[string]string{"a": "1"},
			over:     map[string]any{"a": "overridden", "b": 123, "c": true, "d": 0.5},
			expected: map[string]string{"a": "overridden", "b": "123", "c": "true", "d": "0.5"},
		},
		{
			name:     "write nil as an empty string",
			base:     map[string]string{"a": "1"},
			over:     map[string]any{"a": nil, "b": nil},
			expected: map[string]string{"a": "", "b": ""},
		},
		{
			name:    "refuse a list",
			base:    map[string]string{"a": "1"},
			over:    map[string]any{"b": []any{1}},
			wantErr: "cannot convert a list to a string for 'b'",
		},
		{
			name:     "nil base map",
			base:     nil,
			over:     map[string]any{"a": 1},
			expected: map[string]string{"a": "1"},
		},
		{
			name:     "empty base map",
			base:     map[string]string{},
			over:     map[string]any{"a": "1", "b": "2"},
			expected: map[string]string{"a": "1", "b": "2"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := mergeStringMaps(tt.base, tt.over)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Errorf("mergeStringMaps() error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(result, tt.expected) {
				t.Errorf("mergeStringMaps() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestStructToMapByTags(t *testing.T) {
	input := TestStruct{
		String:         "test",
		Number:         42,
		SliceString:    []string{"a", "b", "c"},
		SliceAnyString: []string{},
		SliceStruct:    []TestEmbedStruct{{Name: "foo"}, {Name: "bar"}},
		Bool:           true,
		Bytes:          []byte("bytes"),
		Required:       "required",
		MapStrStr:      map[string]string{"key": "value"},
		EmbedStruct:    TestEmbedStruct{Name: "embedded"},
		Nested1: TestNested1{
			Nested2: TestNested2{
				Nested3: TestNested3{
					Nested4: TestNested4{
						Nested5: []TestEmbedStruct{{Name: "aaa"}, {Name: "bbb"}},
					},
				},
			},
		},
	}

	expected := map[string]any{
		"string":           "test",
		"number":           42,
		"slice_string":     []string{"a", "b", "c"},
		"slice_any_string": []string{},
		"slice_struct":     []any{map[string]any{"name": "foo"}, map[string]any{"name": "bar"}},
		"bool":             true,
		"bytes":            "bytes",
		"required":         "required",
		"map_str_str":      map[string]string{"key": "value"},
		"embed_struct":     map[string]any{"name": "embedded"},
		"nested1": map[string]any{
			"nested2": map[string]any{
				"nested3": map[string]any{
					"nested4": map[string]any{
						"nested5": []any{
							map[string]any{"name": "aaa"},
							map[string]any{"name": "bbb"},
						},
					},
				},
			},
		},
	}

	result, err := StructToMapByTags(input)
	if err != nil {
		t.Errorf("StructToMapByTags() error = %v", err)
	}

	if !reflect.DeepEqual(result, expected) {
		t.Errorf("StructToMapByTags() = %v, want %v", result, expected)
	}
}

type assignTarget struct {
	Name    string `map:"name" validate:"required"`
	Port    int    `map:"port" validate:"required"`
	Label   string `map:"label"`
	Timeout int    `map:"timeout"`
	Enabled bool   `map:"enabled"`
	Skipped string
}

func TestAssignStruct(t *testing.T) {
	var got assignTarget
	err := AssignStruct(map[string]any{
		"name":    "bulk",
		"port":    "25",
		"label":   42,
		"timeout": "30",
		"Skipped": "ignored",
	}, &got)
	if err != nil {
		t.Fatalf("AssignStruct() error = %v", err)
	}
	want := assignTarget{Name: "bulk", Port: 25, Label: "42", Timeout: 30}
	if got != want {
		t.Errorf("AssignStruct() = %+v, want %+v", got, want)
	}

	// An int that arrives as a number, as one written without quotes does.
	var n assignTarget
	if err := AssignStruct(map[string]any{"name": "n", "port": 0, "timeout": 5}, &n); err != nil || n.Timeout != 5 {
		t.Errorf("AssignStruct() with a numeric int = %+v, %v", n, err)
	}
}

func TestAssignStructErrors(t *testing.T) {
	tests := []struct {
		name   string
		params map[string]any
		want   []string
	}{
		{name: "a required field missing", params: map[string]any{"port": 25, "label": "x"}, want: []string{"params 'name' is required"}},
		{name: "a required string empty", params: map[string]any{"name": "", "port": 25}, want: []string{"params 'name' is required"}},
		{name: "a required int missing", params: map[string]any{"name": "n"}, want: []string{"params 'port' is required"}},
		{name: "an int that is not a number", params: map[string]any{"name": "n", "port": 25, "timeout": "soon"}, want: []string{"params 'timeout' can't convert to int"}},
		{name: "a field of a type it does not assign", params: map[string]any{"name": "n", "port": 25, "enabled": true}, want: []string{"params 'enabled'"}},
		{
			name:   "every problem at once",
			params: map[string]any{"timeout": "soon"},
			want:   []string{"params 'name' is required", "params 'port' is required", "params 'timeout' can't convert to int"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := AssignStruct(tt.params, &assignTarget{})
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("AssignStruct() error = %v, want a *ValidationError", err)
			}
			for _, w := range tt.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q does not contain %q", err, w)
				}
			}
		})
	}
}

func TestFieldTags(t *testing.T) {
	type req struct {
		URL      string            `map:"url"`
		Headers  map[string]string `map:"headers"`
		Option   string            `map:"value,omitempty"`
		Untagged string
		hidden   string `map:"hidden"`
	}
	// A tag is taken as written, as MapToStructByTags takes it.
	want := []string{"url", "headers", "value,omitempty"}
	for _, v := range []any{req{}, &req{}} {
		if got := FieldTags(v); !reflect.DeepEqual(got, want) {
			t.Errorf("FieldTags(%T) = %v, want %v", v, got, want)
		}
	}
	type untagged struct{ Name string }
	if got := FieldTags(untagged{}); got == nil || len(got) != 0 {
		t.Errorf("FieldTags(untagged) = %#v, want empty and not nil", got)
	}
	if got := FieldTags("not a struct"); got != nil {
		t.Errorf("FieldTags(string) = %v, want nil", got)
	}
	_ = req{}.hidden
}

func TestMapToStructByTags_Int(t *testing.T) {
	type dest struct {
		N int `map:"n"`
	}
	tests := []struct {
		in      any
		want    int
		wantErr string
	}{
		{in: 3, want: 3},
		{in: int64(-3), want: -3},
		{in: float64(3), want: 3},
		{in: math.Copysign(0, -1), want: 0},
		{in: "42", want: 42},
		{in: float64(-1 << 63), want: math.MinInt},
		// A number that is not whole was cut down to one, so 2.5 was 2 and
		// -0.5 was 0.
		{in: 2.5, wantErr: "cannot convert 2.5 to int for field 'n': not a whole number"},
		{in: -0.5, wantErr: "not a whole number"},
		{in: math.NaN(), wantErr: "not a whole number"},
		{in: math.Inf(1), wantErr: "not a whole number"},
		// int64 of a float64 out of range is whatever the platform makes of
		// it, such as MaxInt64 on arm64.
		{in: 1e20, wantErr: "cannot convert 1e+20 to int for field 'n': out of range"},
		{in: float64(1 << 63), wantErr: "out of range"},
		{in: -1e20, wantErr: "out of range"},
		{in: "2.5", wantErr: "cannot convert '2.5' to int for field 'n'"},
		{in: "99999999999999999999", wantErr: "cannot convert '99999999999999999999' to int"},
		{in: true, wantErr: "cannot convert bool to int for field 'n'"},
	}
	for _, tt := range tests {
		var got dest
		err := MapToStructByTags(map[string]any{"n": tt.in}, &got)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("%v (%T): error = %v, want %q", tt.in, tt.in, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got.N != tt.want {
			t.Errorf("%v (%T): got %d, %v, want %d", tt.in, tt.in, got.N, err, tt.want)
		}
	}
}

func TestMapToStructByTags_Bool(t *testing.T) {
	type dest struct {
		B bool `map:"b"`
	}
	tests := []struct {
		in      any
		want    bool
		wantErr string
	}{
		{in: true, want: true},
		{in: false, want: false},
		{in: "true", want: true},
		{in: "false", want: false},
		{in: "1", want: true},
		{in: "0", want: false},
		// A number reads as the string of it would, so 1 is true and 0 false.
		{in: 1, want: true},
		{in: int64(1), want: true},
		{in: int64(0), want: false},
		{in: float64(1), want: true},
		{in: float64(0), want: false},
		{in: math.Copysign(0, -1), want: false},
		{in: uint64(1), want: true},
		{in: int64(2), wantErr: "cannot convert 2 to bool for field 'b': use true or false"},
		{in: 0.5, wantErr: "cannot convert 0.5 to bool for field 'b'"},
		{in: "yes", wantErr: "cannot convert 'yes' to bool for field 'b'"},
		{in: []any{}, wantErr: "cannot convert []interface {} to bool for field 'b'"},
	}
	for _, tt := range tests {
		var got dest
		err := MapToStructByTags(map[string]any{"b": tt.in}, &got)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("%v (%T): error = %v, want %q", tt.in, tt.in, err, tt.wantErr)
			}
			continue
		}
		if err != nil || got.B != tt.want {
			t.Errorf("%v (%T): got %v, %v, want %v", tt.in, tt.in, got.B, err, tt.want)
		}
	}
}

func TestMapToStructByTags_NumberKinds(t *testing.T) {
	// Each numeric kind takes a number that fits it, and refuses one that
	// does not, rather than wrap it round or cut it down as a conversion
	// does.
	type dest struct {
		U   uint          `map:"u"`
		U8  uint8         `map:"u8"`
		I8  int8          `map:"i8"`
		I16 int16         `map:"i16"`
		I32 int32         `map:"i32"`
		I64 int64         `map:"i64"`
		F32 float32       `map:"f32"`
		F64 float64       `map:"f64"`
		D   time.Duration `map:"d"`
	}
	tests := []struct {
		key     string
		in      any
		want    any
		wantErr string
	}{
		{key: "u", in: int64(7), want: uint(7)},
		{key: "u", in: float64(7), want: uint(7)},
		{key: "u", in: "7", want: uint(7)},
		{key: "u", in: uint64(math.MaxUint64), want: uint(math.MaxUint)},
		{key: "u", in: int64(-1), wantErr: "cannot convert -1 to uint for field 'u': out of range"},
		{key: "u", in: -1.0, wantErr: "out of range"},
		{key: "u", in: "-1", wantErr: "cannot convert '-1' to uint for field 'u'"},
		{key: "u", in: 1.5, wantErr: "not a whole number"},
		{key: "u", in: float64(1 << 64), wantErr: "out of range"},
		{key: "u8", in: 255, want: uint8(255)},
		{key: "u8", in: 256, wantErr: "cannot convert 256 to uint8 for field 'u8': out of range"},
		{key: "i8", in: -128, want: int8(-128)},
		{key: "i8", in: 128, wantErr: "out of range"},
		{key: "i8", in: -129.0, wantErr: "out of range"},
		{key: "i16", in: "32767", want: int16(32767)},
		{key: "i16", in: "32768", wantErr: "cannot convert '32768' to int16"},
		{key: "i32", in: int64(1 << 40), wantErr: "cannot convert 1099511627776 to int32 for field 'i32': out of range"},
		{key: "i32", in: float64(math.MinInt32), want: int32(math.MinInt32)},
		{key: "i32", in: float64(1 << 31), wantErr: "out of range"},
		{key: "i64", in: uint64(math.MaxInt64), want: int64(math.MaxInt64)},
		{key: "i64", in: uint64(1 << 63), wantErr: "out of range"},
		{key: "i64", in: float64(1 << 63), wantErr: "out of range"},
		{key: "i64", in: float64(-1 << 63), want: int64(math.MinInt64)},
		{key: "f32", in: 1.5, want: float32(1.5)},
		{key: "f32", in: int64(3), want: float32(3)},
		{key: "f32", in: "2.25", want: float32(2.25)},
		{key: "f32", in: 1e39, wantErr: "cannot convert 1e+39 to float32 for field 'f32': out of range"},
		{key: "f32", in: "1e39", wantErr: "cannot convert '1e39' to float32 for field 'f32': out of range"},
		{key: "f32", in: math.Inf(1), wantErr: "cannot convert +Inf to float32 for field 'f32': not a finite number"},
		{key: "f64", in: math.Inf(-1), wantErr: "not a finite number"},
		{key: "f64", in: math.NaN(), wantErr: "not a finite number"},
		// A string is read in base 10, as for an int field.
		{key: "f64", in: "Inf", wantErr: "cannot convert 'Inf' to float64 for field 'f64'"},
		{key: "f64", in: "-infinity", wantErr: "cannot convert '-infinity'"},
		{key: "f64", in: "NaN", wantErr: "cannot convert 'NaN'"},
		{key: "f64", in: "0x1p-2", wantErr: "cannot convert '0x1p-2'"},
		{key: "f64", in: "1_000", wantErr: "cannot convert '1_000'"},
		{key: "f64", in: "1e400", wantErr: "cannot convert '1e400' to float64 for field 'f64': out of range"},
		{key: "f64", in: "-1.5e-3", want: -1.5e-3},
		{key: "f64", in: "+2", want: 2.0},
		{key: "f64", in: ".5", want: 0.5},
		{key: "f64", in: "-", wantErr: "cannot convert '-'"},
		{key: "i64", in: "0x10", wantErr: "cannot convert '0x10' to int64"},
		{key: "i64", in: "1_000", wantErr: "cannot convert '1_000' to int64"},
		{key: "i16", in: "40000", wantErr: "cannot convert '40000' to int16 for field 'i16': out of range"},
		{key: "f64", in: 1e300, want: 1e300},
		{key: "f64", in: uint64(math.MaxUint64), want: float64(math.MaxUint64)},
		{key: "f64", in: "x", wantErr: "cannot convert 'x' to float64 for field 'f64'"},
		{key: "f64", in: true, wantErr: "cannot convert bool to float64 for field 'f64'"},
		// A time.Duration field takes a time.Duration only: a plain
		// conversion made 30 thirty nanoseconds.
		{key: "d", in: 30 * time.Second, want: 30 * time.Second},
		{key: "d", in: int64(30), wantErr: "cannot convert int64 to time.Duration for field 'd': give a time.Duration"},
		{key: "d", in: 1.5, wantErr: "give a time.Duration"},
		{key: "d", in: "30s", wantErr: "give a time.Duration"},
	}
	for _, tt := range tests {
		var got dest
		err := MapToStructByTags(map[string]any{tt.key: tt.in}, &got)
		if tt.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("%s = %v (%T): error = %v, want %q", tt.key, tt.in, tt.in, err, tt.wantErr)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s = %v (%T): error = %v", tt.key, tt.in, tt.in, err)
			continue
		}
		field := reflect.ValueOf(got).FieldByNameFunc(func(name string) bool {
			f, _ := reflect.TypeFor[dest]().FieldByName(name)
			return f.Tag.Get("map") == tt.key
		})
		if v := field.Interface(); v != tt.want {
			t.Errorf("%s = %v (%T): got %v (%T), want %v (%T)", tt.key, tt.in, tt.in, v, v, tt.want, tt.want)
		}
	}
}

// A required list is taken from a []any, as YAML and JSON give one, and
// refused only when it is missing or not a list.
func TestMapToStructByTags_RequiredSlices(t *testing.T) {
	type dest struct {
		Strings []string          `map:"strings" validate:"required"`
		Structs []TestEmbedStruct `map:"structs" validate:"required"`
	}
	var got dest
	params := map[string]any{
		"strings": []any{"a", "b"},
		"structs": []any{map[string]any{"name": "x"}},
	}
	if err := MapToStructByTags(params, &got); err != nil {
		t.Fatal(err)
	}
	want := dest{Strings: []string{"a", "b"}, Structs: []TestEmbedStruct{{Name: "x"}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}

	for _, tt := range []struct {
		params map[string]any
		want   string
	}{
		{map[string]any{"structs": []any{}}, "required field 'strings' is missing or not a []string"},
		{map[string]any{"strings": "a", "structs": []any{}}, "required field 'strings' is missing or not a []string"},
		{map[string]any{"strings": []any{}}, "required field 'structs' is missing or not a list of maps"},
		{map[string]any{"strings": []any{1}, "structs": []any{}}, "element 0 has type int, expected string in field 'strings'"},
		{map[string]any{"strings": []any{}, "structs": []any{"a"}}, "element 0 of field 'structs' has type string, expected a map"},
	} {
		if err := MapToStructByTags(tt.params, &dest{}); err == nil || err.Error() != tt.want {
			t.Errorf("MapToStructByTags(%v) = %v, want %q", tt.params, err, tt.want)
		}
	}
}

// A []byte field keeps its value when the key is missing, and refuses a
// value that is not a string.
func TestMapToStructByTags_Bytes(t *testing.T) {
	type dest struct {
		Bytes []byte `map:"bytes"`
	}
	for _, params := range []map[string]any{{}, {"bytes": nil}} {
		got := dest{Bytes: []byte("kept")}
		if err := MapToStructByTags(params, &got); err != nil || string(got.Bytes) != "kept" {
			t.Errorf("MapToStructByTags(%v) = %v, %q, want the value kept", params, err, got.Bytes)
		}
	}
	got := dest{}
	if err := MapToStructByTags(map[string]any{"bytes": "new"}, &got); err != nil || string(got.Bytes) != "new" {
		t.Errorf("MapToStructByTags(string) = %v, %q, want %q", err, got.Bytes, "new")
	}
	want := "expected string for field 'bytes' to convert to []byte"
	if err := MapToStructByTags(map[string]any{"bytes": 1}, &dest{}); err == nil || err.Error() != want {
		t.Errorf("MapToStructByTags(1) = %v, want %q", err, want)
	}
	type required struct {
		Bytes []byte `map:"bytes" validate:"required"`
	}
	want = "required field 'bytes' is missing"
	if err := MapToStructByTags(map[string]any{}, &required{}); err == nil || err.Error() != want {
		t.Errorf("MapToStructByTags(missing) = %v, want %q", err, want)
	}
}

// A required list of an element type that nothing is taken into is
// refused, rather than left empty.
func TestMapToStructByTags_RequiredSliceOfOtherType(t *testing.T) {
	var dest struct {
		Ints []int `map:"ints" validate:"required"`
	}
	want := "required field 'ints' is a list of int, which cannot be given"
	if err := MapToStructByTags(map[string]any{"ints": []any{1}}, &dest); err == nil || err.Error() != want {
		t.Errorf("MapToStructByTags() = %v, want %q", err, want)
	}
}

// Each kind of field takes its value as MapToStructByTags has taken it,
// pinned before the function is split.
func TestMapToStructByTags_Fields(t *testing.T) {
	type labels map[string]string
	type name string
	type dest struct {
		Untagged string
		hidden   string             `map:"hidden"`
		Text     string             `map:"text"`
		Name     name               `map:"name"`
		Labels   labels             `map:"labels"`
		Any      map[string]any     `map:"any"`
		Headers  map[string]string  `map:"headers"`
		Embed    TestEmbedStruct    `map:"embed"`
		Pointers []*TestEmbedStruct `map:"pointers"`
		Wait     time.Duration      `map:"wait"`
		Ratio    float32            `map:"ratio"`
		Flag     bool               `map:"flag"`
	}
	got := dest{Untagged: "u", hidden: "h", Text: "kept", Headers: map[string]string{"a": "1"}}
	params := map[string]any{
		"Untagged": "x",
		"hidden":   "x",
		"name":     "probe",
		"labels":   map[string]any{"k": 1},
		"any":      map[string]any{"k": 1},
		"headers":  map[string]any{"b": 2},
		"embed":    map[string]any{"name": "e"},
		"pointers": []any{map[string]any{"name": "p"}},
		"wait":     time.Second,
		"ratio":    "1.5",
		"flag":     "true",
	}
	if err := MapToStructByTags(params, &got); err != nil {
		t.Fatal(err)
	}
	want := dest{
		Untagged: "u",
		hidden:   "h",
		Text:     "kept",
		Name:     "probe",
		Labels:   labels{"k": "1"},
		Any:      map[string]any{"k": 1},
		Headers:  map[string]string{"a": "1", "b": "2"},
		Embed:    TestEmbedStruct{Name: "e"},
		Pointers: []*TestEmbedStruct{{Name: "p"}},
		Wait:     time.Second,
		Ratio:    1.5,
		Flag:     true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}

	for _, tt := range []struct {
		name   string
		params map[string]any
		want   string
	}{
		{"a number into a string", map[string]any{"text": 12}, "12"},
		{"nil into a string", map[string]any{"text": nil}, "kept"},
	} {
		got := dest{Text: "kept"}
		if err := MapToStructByTags(tt.params, &got); err != nil || got.Text != tt.want {
			t.Errorf("%s: got %q, %v, want %q", tt.name, got.Text, err, tt.want)
		}
	}
}

// What a field cannot take is refused, naming the field.
func TestMapToStructByTags_Refuses(t *testing.T) {
	type dest struct {
		Any     map[string]any    `map:"any"`
		Headers map[string]string `map:"headers"`
		Flag    bool              `map:"flag"`
		Count   int               `map:"count"`
	}
	type inner struct {
		N int `map:"n"`
	}
	type nested struct {
		Inner  inner   `map:"inner"`
		Inners []inner `map:"inners"`
	}
	type required struct {
		Embed   TestEmbedStruct   `map:"embed" validate:"required"`
		Headers map[string]string `map:"headers" validate:"required"`
	}
	for _, tt := range []struct {
		name   string
		params map[string]any
		dest   any
		want   string
	}{
		{"a string into a map", map[string]any{"any": "x"}, &dest{}, "cannot assign string to field 'any' of type map[string]interface {}"},
		{"a list into a string map", map[string]any{"headers": map[string]any{"a": []any{1}}}, &dest{}, "in field 'headers'"},
		{"a word into a bool", map[string]any{"flag": "maybe"}, &dest{}, "'flag'"},
		{"a fraction into an int", map[string]any{"count": 1.5}, &dest{}, "cannot convert 1.5 to int for field 'count': not a whole number"},
		{"a missing struct", map[string]any{"headers": map[string]any{}}, &required{}, "required field 'embed' is missing or not a map[string]any"},
		{"a missing string map", map[string]any{"embed": map[string]any{}}, &required{}, "expected map[string]any for field 'headers'"},
		{"an error in a nested struct", map[string]any{"inner": map[string]any{"n": "x"}}, &nested{}, "cannot convert 'x' to int for field 'n'"},
		{"an error in a list of structs", map[string]any{"inners": []any{map[string]any{"n": "x"}}}, &nested{}, "cannot convert 'x' to int for field 'n'"},
	} {
		err := MapToStructByTags(tt.params, tt.dest)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error = %v, want it to contain %q", tt.name, err, tt.want)
		}
	}
}

// An optional field given a value of another shape is refused, as a number
// is, rather than left as it is with the value dropped. The error names the
// field, what it takes and what it was given, and not the value, which may
// be a secret.
func TestMapToStructByTags_RefusesOptionalOfOtherShape(t *testing.T) {
	type dest struct {
		Env      map[string]string  `map:"env"`
		Embed    TestEmbedStruct    `map:"embed"`
		Names    []string           `map:"names"`
		Structs  []TestEmbedStruct  `map:"structs"`
		Pointers []*TestEmbedStruct `map:"pointers"`
	}
	for _, tt := range []struct {
		key  string
		v    any
		want string
	}{
		{"env", "TOKEN=s3cret", "cannot assign a string to field 'env': give a map of names to values"},
		{"env", []any{"TOKEN=s3cret"}, "cannot assign a list to field 'env': give a map of names to values"},
		{"env", 5, "cannot assign a number to field 'env': give a map of names to values"},
		{"env", false, "cannot assign a bool to field 'env': give a map of names to values"},
		{"env", map[string]int{"A": 1}, "cannot assign map[string]int to field 'env': give a map of names to values"},
		{"embed", "s3cret", "cannot assign a string to field 'embed': give a map"},
		{"embed", []any{1}, "cannot assign a list to field 'embed': give a map"},
		{"names", "s3cret", "cannot assign a string to field 'names': give a list of strings"},
		{"names", map[string]any{"a": 1}, "cannot assign a map to field 'names': give a list of strings"},
		{"structs", map[string]any{"name": "s3cret"}, "cannot assign a map to field 'structs': give a list of maps"},
		{"pointers", "s3cret", "cannot assign a string to field 'pointers': give a list of maps"},
	} {
		if err := MapToStructByTags(map[string]any{tt.key: tt.v}, &dest{}); err == nil || err.Error() != tt.want {
			t.Errorf("%s: %v: error = %v, want %q", tt.key, tt.v, err, tt.want)
		}
	}
}

// An optional field left out, or given a null or a value with nothing in it,
// whatever its shape, is left as it is, as nothing is dropped; and the maps
// and lists Go code gives are taken as before.
func TestMapToStructByTags_TakesOptionalEmptyAndTyped(t *testing.T) {
	type dest struct {
		Env     map[string]string `map:"env"`
		Embed   TestEmbedStruct   `map:"embed"`
		Names   []string          `map:"names"`
		Structs []TestEmbedStruct `map:"structs"`
	}
	kept := func() dest {
		return dest{
			Env:     map[string]string{"A": "1"},
			Embed:   TestEmbedStruct{Name: "e"},
			Names:   []string{"n"},
			Structs: []TestEmbedStruct{{Name: "s"}},
		}
	}
	got := kept()
	if err := MapToStructByTags(map[string]any{}, &got); err != nil || !reflect.DeepEqual(got, kept()) {
		t.Errorf("nothing given: %+v, %v", got, err)
	}
	for _, key := range []string{"env", "embed", "names", "structs"} {
		for _, v := range []any{nil, "", map[string]any{}, []any{}} {
			want := kept()
			if list, ok := v.([]any); ok && key == "names" {
				want.Names = make([]string, len(list))
			}
			got := kept()
			if err := MapToStructByTags(map[string]any{key: v}, &got); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("%s: %#v: got %+v, %v, want %+v", key, v, got, err, want)
			}
		}
	}

	got = kept()
	if err := MapToStructByTags(map[string]any{"env": map[string]string{"B": "2"}, "names": []string{"x"}}, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Env, map[string]string{"A": "1", "B": "2"}) || !slices.Equal(got.Names, []string{"x"}) {
		t.Errorf("typed values: got %+v", got)
	}
}

// A list whose elements DecodeParams does not fill, such as a []any, is left
// to the action to read from its params, as probe-db reads its params.
func TestMapToStructByTags_LeavesListOfOtherElements(t *testing.T) {
	var dest struct {
		Params []any `map:"params"`
	}
	if err := MapToStructByTags(map[string]any{"params": []any{1, "a"}}, &dest); err != nil || dest.Params != nil {
		t.Errorf("got %v, %v, want the field left as it is", dest.Params, err)
	}
}

// A null leaves a field as it is, as a missing key does, and a map that a
// field cannot take is refused, rather than either of them panicking.
func TestMapToStructByTags_NullAndOtherMaps(t *testing.T) {
	type key string
	type text string
	type dest struct {
		Vars  map[string]any `map:"vars"`
		Value any            `map:"value"`
		Ptr   *string        `map:"ptr"`
		Named map[key]text   `map:"named"`
	}
	s := "kept"
	got := dest{Vars: map[string]any{"a": 1}, Value: "kept", Ptr: &s}
	if err := MapToStructByTags(map[string]any{"vars": nil, "value": nil, "ptr": nil}, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Vars, map[string]any{"a": 1}) || got.Value != "kept" || got.Ptr != &s {
		t.Errorf("a null changed the fields: %#v", got)
	}

	if err := MapToStructByTags(map[string]any{"named": map[string]any{"k": 1}}, &got); err != nil {
		t.Fatal(err)
	}
	if want := (map[key]text{"k": "1"}); !reflect.DeepEqual(got.Named, want) {
		t.Errorf("Named = %#v, want %#v", got.Named, want)
	}

	want := "cannot assign map[string]int to field 'vars' of type map[string]interface {}"
	if err := MapToStructByTags(map[string]any{"vars": map[string]int{"a": 1}}, &dest{}); err == nil || err.Error() != want {
		t.Errorf("MapToStructByTags(map[string]int) = %v, want %q", err, want)
	}
}

// A null for a required field is refused as a missing key is, whatever the
// field's type.
func TestMapToStructByTags_RequiredNull(t *testing.T) {
	type dest struct {
		Text  string         `map:"text" validate:"required"`
		Vars  map[string]any `map:"vars" validate:"required"`
		Value any            `map:"value" validate:"required"`
		Ptr   *string        `map:"ptr" validate:"required"`
		Flag  bool           `map:"flag" validate:"required"`
		Count int            `map:"count" validate:"required"`
	}
	p := "p"
	full := map[string]any{"text": "t", "vars": map[string]any{}, "value": 1, "ptr": &p, "flag": true, "count": 1}
	for _, key := range []string{"text", "vars", "value", "ptr", "flag", "count"} {
		params := maps.Clone(full)
		params[key] = nil
		want := "required field '" + key + "' is missing"
		if err := MapToStructByTags(params, &dest{}); err == nil || err.Error() != want {
			t.Errorf("%s: null = %v, want %q", key, err, want)
		}
	}
}

// An empty string for a required string field is refused: a key given,
// but empty, is a mistake rather than a value.
func TestMapToStructByTags_RequiredEmptyString(t *testing.T) {
	type name string
	var dest struct {
		Text name   `map:"text" validate:"required"`
		Opt  string `map:"opt"`
	}
	want := "required field 'text' is empty"
	if err := MapToStructByTags(map[string]any{"text": ""}, &dest); err == nil || err.Error() != want {
		t.Errorf("MapToStructByTags(empty) = %v, want %q", err, want)
	}
	if err := MapToStructByTags(map[string]any{"text": "t", "opt": ""}, &dest); err != nil || dest.Text != "t" {
		t.Errorf("MapToStructByTags(optional empty) = %v, %q", err, dest.Text)
	}
}

// A list is taken into an array only of its length.
func TestMapToStructByTags_Arrays(t *testing.T) {
	type dest struct {
		Pair [2]any  `map:"pair"`
		Ptr  *[2]any `map:"ptr"`
	}
	var got dest
	if err := MapToStructByTags(map[string]any{"pair": []any{1, "a"}}, &got); err != nil || got.Pair != [2]any{1, "a"} {
		t.Errorf("pair = %v, %v, want [1 a]", got.Pair, err)
	}
	for _, tt := range []struct {
		params map[string]any
		want   string
	}{
		{map[string]any{"pair": []any{1}}, "cannot assign a list of 1 to field 'pair' of type [2]interface {}"},
		{map[string]any{"pair": []any{1, 2, 3}}, "cannot assign a list of 3 to field 'pair' of type [2]interface {}"},
		{map[string]any{"ptr": []any{}}, "cannot assign a list of 0 to field 'ptr' of type *[2]interface {}"},
	} {
		if err := MapToStructByTags(tt.params, &dest{}); err == nil || err.Error() != tt.want {
			t.Errorf("MapToStructByTags(%v) = %v, want %q", tt.params, err, tt.want)
		}
	}
}
