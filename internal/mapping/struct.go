// Package mapping converts between untyped action parameter maps and
// tagged Go structs.
package mapping

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/mozership/probe/internal/kind"
)

const (
	tagMap        = "map"
	tagValidate   = "validate"
	labelRequired = "required"
)

// ValidationError collects validation messages produced while assigning
// action parameters to a struct.
type ValidationError struct {
	messages []string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation error:\n%s", strings.Join(e.messages, "\n"))
}

func (e *ValidationError) HasError() bool {
	return len(e.messages) > 0
}

func (e *ValidationError) AddMessage(s string) {
	e.messages = append(e.messages, s)
}

// mergeStringMaps returns a new map of base with the values of over put
// over it, each written as StringMap writes it.
//
// Example:
//
//	base := map[string]string{"a": "1", "b": "2"}
//	over := map[string]any{"b": "overridden", "c": 3, "d": nil}
//	result, err := mergeStringMaps(base, over)
//	// result: map[string]string{"a": "1", "b": "overridden", "c": "3", "d": ""}
func mergeStringMaps(base map[string]string, over map[string]any) (map[string]string, error) {
	strs, err := StringMap(over)
	if err != nil {
		return nil, err
	}
	res := make(map[string]string, len(base)+len(strs))
	maps.Copy(res, base)
	maps.Copy(res, strs)
	return res, nil
}

func fromAnySlice[T any](s []any) ([]T, error) {
	res := make([]T, len(s))
	for i, v := range s {
		val, ok := v.(T)
		if !ok {
			return nil, fmt.Errorf("element %d has type %T, expected %T", i, v, *new(T))
		}
		res[i] = val
	}
	return res, nil
}

// boolParam reads a parameter for a bool field: a bool, a string that
// strconv.ParseBool reads, such as "true" or "1", or a number equal to 0 or
// 1, which reads as the same string would. Anything else is an error,
// rather than false.
func boolParam(v any, key string) (bool, error) {
	switch val := v.(type) {
	case bool:
		return val, nil
	case string:
		b, err := strconv.ParseBool(val)
		if err != nil {
			return false, fmt.Errorf("cannot convert '%s' to bool for field '%s'", val, key)
		}
		return b, nil
	}
	n, ok := number(v)
	if !ok {
		return false, fmt.Errorf("cannot convert %T to bool for field '%s'", v, key)
	}
	switch {
	case n.equals(0):
		return false, nil
	case n.equals(1):
		return true, nil
	}
	return false, fmt.Errorf("cannot convert %v to bool for field '%s': use true or false", v, key)
}

// numeric is a number a parameter holds, kept as the kind it came as, so
// that an int64 or a uint64 is compared and range checked exactly rather
// than through a float64.
type numeric struct {
	kind reflect.Kind // reflect.Int64, reflect.Uint64 or reflect.Float64
	i    int64
	u    uint64
	f    float64
}

// number reads v when it is of a numeric kind.
func number(v any) (numeric, bool) {
	if v == nil {
		return numeric{}, false
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return numeric{kind: reflect.Int64, i: rv.Int()}, true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return numeric{kind: reflect.Uint64, u: rv.Uint()}, true
	case reflect.Float32, reflect.Float64:
		return numeric{kind: reflect.Float64, f: rv.Float()}, true
	}
	return numeric{}, false
}

// equals reports whether n is the small whole number m. A negative zero
// equals 0.
func (n numeric) equals(m int64) bool {
	switch n.kind {
	case reflect.Int64:
		return n.i == m
	case reflect.Uint64:
		return m >= 0 && n.u == uint64(m)
	default:
		return n.f == float64(m)
	}
}

// durationType is the type of a time.Duration field, which takes only a
// time.Duration: a number has no unit, and reading it as nanoseconds, as a
// plain conversion does, makes 30 thirty nanoseconds. An action reads a
// duration it takes as text or seconds first, with ParseTimeout.
var durationType = reflect.TypeFor[time.Duration]()

// isDecimalFloat reports whether s is written as a decimal number, with an
// optional sign, digits, a point and an exponent, and nothing else.
func isDecimalFloat(s string) bool {
	s = strings.TrimLeft(s, "+-")
	if s == "" {
		return false
	}
	digits := false
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits = true
		case r == '.' || r == 'e' || r == 'E' || r == '+' || r == '-':
		default:
			return false
		}
	}
	return digits
}

// isNumberKind reports whether a field of kind k is read by numberParam.
func isNumberKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// numberParam reads a parameter for a field of an int, uint or float kind
// of type t: a number of any kind, as JSON and protobuf give a float64, or
// a numeric string. A number that does not fit t is an error, rather than
// cut down or wrapped round as a plain conversion does it: int64(2.5) is 2,
// uint(-1) is the largest uint, and int32(1<<40) is 0. For an int or uint
// that means a number that is not whole, or out of t's range; for a float,
// one that is not finite, or beyond the largest float32 for a float32. A
// string is read in base 10 for every kind: strconv.ParseFloat also reads
// hexadecimal, underscores, "Inf" and "NaN", which an int field never took,
// so a float field refuses them too.
func numberParam(v any, t reflect.Type, key string) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	if t == durationType {
		if d, ok := v.(time.Duration); ok {
			out.SetInt(int64(d))
			return out, nil
		}
		return out, fmt.Errorf("cannot convert %T to %s for field '%s': give a time.Duration", v, t, key)
	}
	if s, ok := v.(string); ok {
		return numberFromString(s, t, key)
	}

	n, ok := number(v)
	if !ok {
		return out, fmt.Errorf("cannot convert %T to %s for field '%s'", v, t, key)
	}
	outOfRange := fmt.Errorf("cannot convert %v to %s for field '%s': out of range", v, t, key)

	switch {
	case !isIntKind(t.Kind()) && !isUintKind(t.Kind()):
		return floatValue(n, v, t, key, outOfRange)
	case n.kind == reflect.Float64:
		return wholeValue(n.f, v, t, key, outOfRange)
	case isIntKind(t.Kind()):
		return intValue(n, t, outOfRange)
	default:
		return uintValue(n, t, outOfRange)
	}
}

func isIntKind(k reflect.Kind) bool {
	return k >= reflect.Int && k <= reflect.Int64
}

func isUintKind(k reflect.Kind) bool {
	return k >= reflect.Uint && k <= reflect.Uint64
}

// numberFromString reads s in base 10 for a field of type t.
func numberFromString(s string, t reflect.Type, key string) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	bits := t.Bits()
	var err error
	switch {
	case isIntKind(t.Kind()):
		var i int64
		if i, err = strconv.ParseInt(s, 10, bits); err == nil {
			out.SetInt(i)
		}
	case isUintKind(t.Kind()):
		var u uint64
		if u, err = strconv.ParseUint(s, 10, bits); err == nil {
			out.SetUint(u)
		}
	default:
		var f float64
		if !isDecimalFloat(s) {
			err = strconv.ErrSyntax
		} else if f, err = strconv.ParseFloat(s, bits); err == nil {
			out.SetFloat(f)
		}
	}
	if errors.Is(err, strconv.ErrRange) {
		return out, fmt.Errorf("cannot convert '%s' to %s for field '%s': out of range", s, t, key)
	}
	if err != nil {
		return out, fmt.Errorf("cannot convert '%s' to %s for field '%s'", s, t, key)
	}
	return out, nil
}

// floatValue reads n, which v holds, for a float field of type t.
func floatValue(n numeric, v any, t reflect.Type, key string, outOfRange error) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	f := n.f
	switch n.kind {
	case reflect.Int64:
		f = float64(n.i)
	case reflect.Uint64:
		f = float64(n.u)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return out, fmt.Errorf("cannot convert %v to %s for field '%s': not a finite number", v, t, key)
	}
	if t.Bits() == 32 && math.Abs(f) > math.MaxFloat32 {
		return out, outOfRange
	}
	out.SetFloat(f)
	return out, nil
}

// wholeValue reads the float f, which v holds, for an int or uint field of
// type t.
func wholeValue(f float64, v any, t reflect.Type, key string, outOfRange error) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	if math.IsNaN(f) || math.IsInf(f, 0) || f != math.Trunc(f) {
		return out, fmt.Errorf("cannot convert %v to %s for field '%s': not a whole number", v, t, key)
	}
	// The bounds are powers of two, which a float64 holds exactly, and
	// the upper one is exclusive, as float64 of the largest value
	// rounds up to it.
	limit := math.Ldexp(1, t.Bits())
	if isIntKind(t.Kind()) {
		if f < -limit/2 || f >= limit/2 {
			return out, outOfRange
		}
		out.SetInt(int64(f))
	} else {
		if f < 0 || f >= limit {
			return out, outOfRange
		}
		out.SetUint(uint64(f))
	}
	return out, nil
}

// intValue reads the integer n for an int field of type t.
func intValue(n numeric, t reflect.Type, outOfRange error) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	bits := t.Bits()
	lo, hi := int64(-1)<<(bits-1), int64(1)<<(bits-1)-1
	switch {
	case n.kind == reflect.Uint64 && n.u > uint64(hi):
		return out, outOfRange
	case n.kind == reflect.Uint64:
		out.SetInt(int64(n.u))
	case n.i < lo || n.i > hi:
		return out, outOfRange
	default:
		out.SetInt(n.i)
	}
	return out, nil
}

// uintValue reads the integer n for a uint field of type t.
func uintValue(n numeric, t reflect.Type, outOfRange error) (reflect.Value, error) {
	out := reflect.New(t).Elem()
	hi := uint64(math.MaxUint64) >> (64 - t.Bits())
	switch {
	case n.kind == reflect.Int64 && (n.i < 0 || uint64(n.i) > hi):
		return out, outOfRange
	case n.kind == reflect.Int64:
		out.SetUint(uint64(n.i))
	case n.u > hi:
		return out, outOfRange
	default:
		out.SetUint(n.u)
	}
	return out, nil
}

// MapToStructByTags converts a map[string]any to a struct using struct tags.
// Fields are mapped using the "map" tag, and validation is performed using the "validate" tag.
// Supports nested structs, []byte fields, and map[string]string fields.
//
// Example:
//
//	type User struct {
//	  Name     string            `map:"name" validate:"required"`
//	  Age      int               `map:"age"`
//	  Metadata map[string]string `map:"metadata"`
//	}
//
//	params := map[string]any{
//	  "name": "John",
//	  "age": 30,
//	  "metadata": map[string]any{"role": "admin", "dept": "IT"},
//	}
//
//	var user User
//	err := MapToStructByTags(params, &user)
//	// user.Name = "John", user.Age = 30, user.Metadata = {"role": "admin", "dept": "IT"}
func MapToStructByTags(params map[string]any, dest any) error {
	val := reflect.ValueOf(dest).Elem()
	typ := val.Type()

	for i := 0; i < val.NumField(); i++ {
		key := typ.Field(i).Tag.Get(tagMap)
		if key == "" {
			continue
		}
		required := typ.Field(i).Tag.Get(tagValidate) == labelRequired
		if err := assignField(val.Field(i), params, key, required); err != nil {
			return err
		}
	}

	return nil
}

// assignField sets field from params[key], by the kind of the field.
func assignField(field reflect.Value, params map[string]any, key string, required bool) error {
	switch {
	case field.Kind() == reflect.Struct:
		return assignStruct(field, params, key, required)
	case field.Type() == reflect.TypeFor[map[string]string]():
		return assignStringMap(field, params, key, required)
	case field.Type() == reflect.TypeFor[[]byte]():
		return assignBytes(field, params, key, required)
	case field.Kind() == reflect.Slice:
		switch field.Type().Elem().Kind() {
		case reflect.String:
			return assignStringSlice(field, params, key, required)
		case reflect.Struct, reflect.Pointer:
			return assignStructSlice(field, params, key, required)
		default:
			// Nothing is taken into a list of another element type, such as
			// []any, which an action reads from its params itself.
			if required {
				return fmt.Errorf("required field '%s' is a list of %s, which cannot be given", key, field.Type().Elem())
			}
			return nil
		}
	default:
		return assignValue(field, params, key, required)
	}
}

// refuseOther returns the error of v, a value of another shape than the
// optional field key takes, which want tells. A null, or a value with nothing
// in it, is no error: the field is left as it is, and nothing is dropped. The
// error does not show v, which may hold a secret.
func refuseOther(v any, key, want string) error {
	if kind.Empty(v) {
		return nil
	}
	given := fmt.Sprintf("%T", v)
	if k, ok := kind.Of(v); ok {
		given = "a " + k
	}
	return fmt.Errorf("cannot assign %s to field '%s': give %s", given, key, want)
}

func assignStruct(field reflect.Value, params map[string]any, key string, required bool) error {
	nested, ok := params[key].(map[string]any)
	if !ok {
		if required {
			return fmt.Errorf("required field '%s' is missing or not a map[string]any", key)
		}
		return refuseOther(params[key], key, "a map")
	}
	return MapToStructByTags(nested, field.Addr().Interface())
}

// assignStringMap merges params[key] into the map field has.
func assignStringMap(field reflect.Value, params map[string]any, key string, required bool) error {
	base := field.Interface().(map[string]string)
	if strs, ok := params[key].(map[string]string); ok {
		merged := make(map[string]string, len(base)+len(strs))
		maps.Copy(merged, base)
		maps.Copy(merged, strs)
		field.Set(reflect.ValueOf(merged))
		return nil
	}
	v, ok := params[key].(map[string]any)
	if !ok {
		if required {
			return fmt.Errorf("expected map[string]any for field '%s'", key)
		}
		if err := refuseOther(params[key], key, "a map of names to values"); err != nil {
			return err
		}
	}
	merged, err := mergeStringMaps(base, v)
	if err != nil {
		return fmt.Errorf("%w in field '%s'", err, key)
	}
	field.Set(reflect.ValueOf(merged))
	return nil
}

// assignBytes sets field to the string params[key] has, keeping its value
// when the key is missing or null.
func assignBytes(field reflect.Value, params map[string]any, key string, required bool) error {
	v, present := params[key]
	if !present || v == nil {
		if required {
			return fmt.Errorf("required field '%s' is missing", key)
		}
		return nil
	}
	s, ok := v.(string)
	if !ok {
		return fmt.Errorf("expected string for field '%s' to convert to []byte", key)
	}
	field.Set(reflect.ValueOf([]byte(s)))
	return nil
}

func assignStringSlice(field reflect.Value, params map[string]any, key string, required bool) error {
	switch v := params[key].(type) {
	case []string:
		field.Set(reflect.ValueOf(v))
	case []any:
		strs, err := fromAnySlice[string](v)
		if err != nil {
			return fmt.Errorf("%w in field '%s'", err, key)
		}
		field.Set(reflect.ValueOf(strs))
	default:
		if required {
			return fmt.Errorf("required field '%s' is missing or not a []string", key)
		}
		return refuseOther(v, key, "a list of strings")
	}
	return nil
}

// assignStructSlice appends a struct, or a pointer to one, to field for each
// map of the list params[key] has.
func assignStructSlice(field reflect.Value, params map[string]any, key string, required bool) error {
	items, ok := params[key].([]any)
	if !ok {
		if required {
			return fmt.Errorf("required field '%s' is missing or not a list of maps", key)
		}
		return refuseOther(params[key], key, "a list of maps")
	}
	elemType := field.Type().Elem()
	isPointer := elemType.Kind() == reflect.Pointer
	structType := elemType
	if isPointer {
		structType = elemType.Elem()
	}
	for i, item := range items {
		nested, ok := item.(map[string]any)
		if !ok {
			return fmt.Errorf("element %d of field '%s' has type %T, expected a map", i, key, item)
		}
		p := reflect.New(structType)
		if err := MapToStructByTags(nested, p.Interface()); err != nil {
			return err
		}
		if isPointer {
			field.Set(reflect.Append(field, p))
		} else {
			field.Set(reflect.Append(field, p.Elem()))
		}
	}
	return nil
}

// assignValue sets a field of any other kind, which an unexported field
// is left out of.
func assignValue(field reflect.Value, params map[string]any, key string, required bool) error {
	v, ok := params[key]
	if !ok || v == nil && required {
		if required {
			return fmt.Errorf("required field '%s' is missing", key)
		}
		return nil
	}
	if required && field.Kind() == reflect.String {
		if s, ok := v.(string); ok && s == "" {
			return fmt.Errorf("required field '%s' is empty", key)
		}
	}
	if !field.CanSet() {
		return nil
	}
	switch {
	// A number goes through numberParam even of the field's own type, so
	// that a NaN or an infinity is refused there.
	case v != nil && reflect.TypeOf(v) == field.Type() && !isNumberKind(field.Kind()):
		field.Set(reflect.ValueOf(v))
	case field.Kind() == reflect.Bool:
		b, err := boolParam(v, key)
		if err != nil {
			return err
		}
		field.SetBool(b)
	case isNumberKind(field.Kind()):
		n, err := numberParam(v, field.Type(), key)
		if err != nil {
			return err
		}
		field.Set(n)
	default:
		return convertValue(field, v, key)
	}
	return nil
}

// arrayLen returns the length of an array type, or of the array a pointer
// type points to.
func arrayLen(t reflect.Type) (int, bool) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Array {
		return 0, false
	}
	return t.Len(), true
}

// convertValue sets field to v of another type. A null leaves the field
// as it is, as a missing key does. A string field takes how v prints, a
// field of a map of strings takes a map[string]any with each value
// printed, and any other field takes v as Go assigns or converts it.
func convertValue(field reflect.Value, v any, key string) error {
	if v == nil {
		return nil
	}
	fieldType := field.Type()
	valueType := reflect.TypeOf(v)
	m, isAnyMap := v.(map[string]any)
	switch {
	case fieldType.Kind() == reflect.String:
		field.SetString(fmt.Sprintf("%v", v))
	case isAnyMap && fieldType.Kind() == reflect.Map && fieldType.Key().Kind() == reflect.String && fieldType.Elem().Kind() == reflect.String:
		strs := reflect.MakeMapWithSize(fieldType, len(m))
		for k, val := range m {
			strs.SetMapIndex(reflect.ValueOf(k).Convert(fieldType.Key()), reflect.ValueOf(fmt.Sprintf("%v", val)).Convert(fieldType.Elem()))
		}
		field.Set(strs)
	case valueType.AssignableTo(fieldType):
		field.Set(reflect.ValueOf(v))
	case valueType.ConvertibleTo(fieldType):
		rv := reflect.ValueOf(v)
		// A list converts to an array only of its length, which Convert
		// panics short of and cuts down to beyond.
		if n, ok := arrayLen(fieldType); ok && rv.Kind() == reflect.Slice && rv.Len() != n {
			return fmt.Errorf("cannot assign a list of %d to field '%s' of type %s", rv.Len(), key, fieldType)
		}
		field.Set(rv.Convert(fieldType))
	default:
		return fmt.Errorf("cannot assign %T to field '%s' of type %s", v, key, fieldType)
	}
	return nil
}

// FieldTags returns the names the "map" tags of v's fields give, v being a
// struct or a pointer to one: the keys MapToStructByTags fills it from, in
// the order of the fields. A tag is taken as it is written, as
// MapToStructByTags takes it, and a field without one has no key. A struct
// with no tagged field gives an empty list, and anything else nil.
func FieldTags(v any) []string {
	t := reflect.TypeOf(v)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return nil
	}
	names := []string{}
	for f := range t.Fields() {
		if name := f.Tag.Get(tagMap); name != "" && f.IsExported() {
			names = append(names, name)
		}
	}
	return names
}

// StructToMapByTags converts a struct to a map[string]any using struct tags.
// Fields are mapped using the "map" tag. Supports nested structs, []byte fields, and map[string]string fields.
// This is the inverse operation of MapToStructByTags.
//
// Example:
//
//	type User struct {
//	  Name     string            `map:"name"`
//	  Age      int               `map:"age"`
//	  Metadata map[string]string `map:"metadata"`
//	}
//
//	user := User{
//	  Name: "John",
//	  Age: 30,
//	  Metadata: map[string]string{"role": "admin", "dept": "IT"},
//	}
//
//	result, err := StructToMapByTags(user)
//	// result: map[string]any{
//	//   "name": "John",
//	//   "age": 30,
//	//   "metadata": map[string]string{"role": "admin", "dept": "IT"},
//	// }
func StructToMapByTags(src any) (map[string]any, error) {
	result := make(map[string]any)

	val := reflect.ValueOf(src)
	typ := reflect.TypeOf(src)

	// for pointers, access the actual value
	if val.Kind() == reflect.Pointer {
		val = val.Elem()
		typ = typ.Elem()
	}

	for i := 0; i < val.NumField(); i++ {
		field := val.Field(i)
		fieldType := typ.Field(i)

		// get the map tag
		mapTag := fieldType.Tag.Get(tagMap)
		if mapTag == "" {
			continue
		}

		// when nested struct
		if field.Kind() == reflect.Struct {
			nestedMap, err := StructToMapByTags(field.Interface())
			if err != nil {
				return nil, err
			}
			result[mapTag] = nestedMap

			// when the field is []byte
		} else if field.Type() == reflect.TypeFor[[]byte]() {
			if b, ok := field.Interface().([]byte); ok {
				result[mapTag] = string(b)
			}

		} else if field.Type() == reflect.TypeFor[map[string]string]() {
			// when the field is a map[string]string
			result[mapTag] = field.Interface()

			// when the field is []???(slice)
		} else if field.Kind() == reflect.Slice {
			if fieldType.Type.Elem().Kind() == reflect.Struct {
				// []struct ===> []any{map[string]any{}}
				sliceValue := field
				var anySlice []any
				for i := 0; i < sliceValue.Len(); i++ {
					structElem := sliceValue.Index(i)
					structMap, err := StructToMapByTags(structElem.Interface())
					if err != nil {
						return nil, err
					}
					anySlice = append(anySlice, structMap)
				}
				result[mapTag] = anySlice
			} else {
				// other slice types (string, etc.)
				result[mapTag] = field.Interface()
			}

		} else {
			// when the normal field
			result[mapTag] = field.Interface()
		}
	}

	return result, nil
}

// AssignStruct assigns values from an action's parameter map to a struct using struct tags.
// Supports string and int fields with validation. Used for legacy action parameter assignment.
//
// Example:
//
//	type Config struct {
//	  Name    string `map:"name" validate:"required"`
//	  Timeout int    `map:"timeout"`
//	}
//
//	params := map[string]any{"name": "test", "timeout": "30"}
//	var config Config
//	err := AssignStruct(params, &config)
//	// config.Name = "test", config.Timeout = 30
func AssignStruct(pa map[string]any, st any) error {
	v := reflect.ValueOf(st).Elem()
	t := v.Type()
	e := &ValidationError{}

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		fType := field.Type
		mapKey := field.Tag.Get("map")
		va := field.Tag.Get("validate")
		required := strings.Contains(va, "required")

		if mapKey == "" {
			continue
		}

		value, ok := pa[mapKey]
		if ok {
			switch fType.String() {
			case "string":
				if strValue, ok := value.(string); ok {
					v.Field(i).SetString(strValue)
				} else {
					v.Field(i).SetString(fmt.Sprintf("%v", value))
				}
			case "int":
				var strValue string
				if str, ok := value.(string); ok {
					strValue = str
				} else {
					strValue = fmt.Sprintf("%v", value)
				}
				intValue, err := strconv.Atoi(strValue)
				if err != nil {
					e.AddMessage(fmt.Sprintf("params '%s' can't convert to int: %s", mapKey, err))
				} else {
					v.Field(i).SetInt(int64(intValue))
				}
			default:
				e.AddMessage(fmt.Sprintf("params '%s' not found", mapKey))
			}
		}

		// A required field has to be given, as MapToStructByTags requires; a
		// string also has to be non-empty. Value.String is "" only for an
		// empty string, never for an int, so it cannot tell a missing int.
		if required && (!ok || (fType.Kind() == reflect.String && v.Field(i).String() == "")) {
			e.AddMessage(fmt.Sprintf("params '%s' is required", mapKey))
		}
	}

	if e.HasError() {
		return e
	}

	return nil
}
