package http

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/mozership/probe/internal/contractcheck"
	"github.com/pb33f/libopenapi/datamodel/high/base"
)

// maxStrictDepth bounds how deep undeclared walks into a body.
const maxStrictDepth = 64

// undeclaredProperty is a property of a body that its schema does not
// declare.
type undeclaredProperty struct {
	field    string   // where it is, such as $.items[0].secret
	name     string   // its name
	declared []string // the names the schema declares there
}

// undeclared returns the properties of data, a decoded JSON body, that
// schema does not declare where it says what an object holds: where the
// schema, with those it is composed of by allOf, oneOf and anyOf, declares
// properties or patternProperties and leaves additionalProperties out.
//
// An object whose schema writes additionalProperties is left to the schema:
// true or a schema allows more than it declares, as a map does, and false is
// checked without strict. An object whose schema declares nothing, such as
// one that says only type: object, holds anything.
func undeclared(schema *base.Schema, data any) []undeclaredProperty {
	var out []undeclaredProperty
	walkUndeclared([]*base.Schema{schema}, data, "$", 0, &out)
	return out
}

func walkUndeclared(schemas []*base.Schema, data any, path string, depth int, out *[]undeclaredProperty) {
	if depth > maxStrictDepth {
		return
	}
	all := composed(schemas)
	if len(all) == 0 {
		return
	}

	switch v := data.(type) {
	case map[string]any:
		walkObject(all, v, path, depth, out)
	case []any:
		var items []*base.Schema
		for _, s := range all {
			if s.Items != nil && s.Items.IsA() {
				if is := schemaOf(s.Items.A); is != nil {
					items = append(items, is)
				}
			}
		}
		for i, item := range v {
			walkUndeclared(items, item, fmt.Sprintf("%s[%d]", path, i), depth+1, out)
		}
	}
}

// declarations are what the schemas of an object say it holds.
type declarations struct {
	// open is whether one writes additionalProperties, and additional the
	// schemas written there.
	open       bool
	additional []*base.Schema
	// properties are the schemas of each property, by its name.
	properties map[string][]*base.Schema
	patterns   []patternSchema
}

// patternSchema is the schema of the properties whose names re matches.
type patternSchema struct {
	re     *regexp.Regexp
	schema *base.Schema
}

// declaredBy returns what all, the schemas of an object, declare.
func declaredBy(all []*base.Schema) declarations {
	d := declarations{properties: map[string][]*base.Schema{}}
	for _, s := range all {
		if s.AdditionalProperties != nil {
			d.open = true
			if s.AdditionalProperties.IsA() {
				if as := schemaOf(s.AdditionalProperties.A); as != nil {
					d.additional = append(d.additional, as)
				}
			}
		}
		if s.Properties != nil {
			for name, p := range s.Properties.FromOldest() {
				d.properties[name] = append(d.properties[name], schemaOf(p))
			}
		}
		if s.PatternProperties != nil {
			for pattern, p := range s.PatternProperties.FromOldest() {
				re, err := regexp.Compile(pattern)
				if err != nil {
					continue
				}
				d.patterns = append(d.patterns, patternSchema{re, schemaOf(p)})
			}
		}
	}
	return d
}

// of returns the schemas of the property name, and whether it is declared,
// by its name or by a pattern.
func (d declarations) of(name string) ([]*base.Schema, bool) {
	schemas, ok := d.properties[name]
	for _, p := range d.patterns {
		if p.re.MatchString(name) {
			ok = true
			schemas = append(schemas, p.schema)
		}
	}
	return schemas, ok
}

func walkObject(all []*base.Schema, obj map[string]any, path string, depth int, out *[]undeclaredProperty) {
	d := declaredBy(all)
	report := !d.open && (len(d.properties) > 0 || len(d.patterns) > 0)

	names := make([]string, 0, len(obj))
	for name := range obj {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		field := path + "." + name
		children, isDeclared := d.of(name)
		if !isDeclared {
			if report {
				*out = append(*out, undeclaredProperty{field: field, name: name, declared: sortedKeys(d.properties)})
				continue
			}
			children = d.additional
		}
		walkUndeclared(children, obj[name], field, depth+1, out)
	}
}

// composed returns schemas with those they are composed of by allOf, oneOf
// and anyOf, at any depth, each once.
func composed(schemas []*base.Schema) []*base.Schema {
	var out []*base.Schema
	seen := map[*base.Schema]bool{}
	var add func(s *base.Schema, depth int)
	add = func(s *base.Schema, depth int) {
		if s == nil || seen[s] || depth > maxStrictDepth {
			return
		}
		seen[s] = true
		out = append(out, s)
		for _, list := range [][]*base.SchemaProxy{s.AllOf, s.OneOf, s.AnyOf} {
			for _, p := range list {
				add(schemaOf(p), depth+1)
			}
		}
	}
	for _, s := range schemas {
		add(s, 0)
	}
	return out
}

func sortedKeys(m map[string][]*base.Schema) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// undeclaredViolation is the violation a step reports for p, found in the
// request or the response as in says.
func undeclaredViolation(in string, p undeclaredProperty) map[string]any {
	reason := "the schema declares properties here only by pattern"
	if len(p.declared) > 0 {
		reason = "the schema declares " + strings.Join(p.declared, ", ")
	}
	return contractcheck.Violation(in, fmt.Sprintf("%s property '%s' is not declared in the schema", in, p.name), reason, p.field)
}
