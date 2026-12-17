package app

import (
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// This file is the model of an input type that the GraphQL schema and the OpenAPI document are
// read into, and the walk that finds the cells of a filter or an order: one field of an input,
// at the end of a path, with a value that sets it alone.

type inKind int

const (
	kindScalar inKind = iota
	kindEnum
	kindObject
	kindList
)

type inField struct {
	name     string
	typ      *inType
	required bool
}

// inType is an input type: a scalar (format is its GraphQL scalar name or its OpenAPI format),
// an enum, an object or a list.
type inType struct {
	kind   inKind
	name   string
	format string
	values []string
	fields []inField
	elem   *inType
	oneOf  bool
}

func (t *inType) field(name string) (inField, bool) {
	for _, f := range t.fields {
		if f.name == name {
			return f, true
		}
	}
	return inField{}, false
}

const (
	sampleUUID = "0192a000-0000-7000-8000-000000000001"
	sampleTime = "2026-01-01T00:00:00Z"
	maxDepth   = 6
)

// sample returns a value of t that every rule accepts: the required fields of an object, the
// first field of a oneOf, one item of a list.
func sample(t *inType, depth int) any {
	if depth > maxDepth {
		return nil
	}
	switch t.kind {
	case kindEnum:
		return t.values[0]
	case kindList:
		return []any{sample(t.elem, depth+1)}
	case kindObject:
		out := map[string]any{}
		for _, f := range t.fields {
			if f.required {
				out[f.name] = sample(f.typ, depth+1)
			}
		}
		if len(out) == 0 && len(t.fields) > 0 {
			out[t.fields[0].name] = sample(t.fields[0].typ, depth+1)
		}
		return out
	case kindScalar:
	}
	switch strings.ToLower(t.format) {
	case "uuid":
		return sampleUUID
	case "datetime", "date-time":
		return sampleTime
	case "date":
		return "2026-01-01"
	case "decimal":
		return "1"
	case "int", "integer", "int32", "int64", "bigint":
		return 1
	case "float", "number", "double":
		return 1.5
	case "boolean":
		return true
	}
	return "x"
}

// operatorFilter reports whether an object is the filter of one value (StringFilter, IntFilter,
// an enum filter): a cell of it is the whole filter with one operator.
func operatorFilter(t *inType) bool {
	switch t.name {
	case "StringFilter", "IntFilter", "FloatFilter", "UUIDFilter", "DateTimeFilter", "DecimalFilter", "BooleanFilter":
		return true
	}
	return strings.HasSuffix(t.name, "EnumFilter")
}

// operatorSample is a filter of one value with its first operator set.
func operatorSample(t *inType) any {
	f, ok := t.field("equals")
	if !ok && len(t.fields) > 0 {
		f = t.fields[0]
	}
	if f.typ == nil {
		return map[string]any{}
	}
	return map[string]any{f.name: sample(f.typ, 1)}
}

// cell is one field at the end of path. vals are the values of the object that sets the field
// alone; the field is accepted when one of them is accepted (a condition of AND, OR and NOT is
// a field of the object, and one the entity rejects does not fail the cell).
type cell struct {
	path []string
	vals []map[string]any
}

// cells lists the cells of an input object: a field of a scalar, an enum or an operator filter
// is a cell; an object field is walked and the cells below it carry its name; a field that
// holds the type of its own object (AND, OR, NOT) is one cell whose values hold each field of
// the object in turn. includeEmpty is left out: the schema reserves it and rejects it.
// variants are the values of t to try: each value of an enum (an enum filter may refuse a value
// such as NONE that its schema lists), the list of each value of a list of enums, else one sample.
func variants(t *inType, field string) []any {
	switch {
	case t.kind == kindEnum:
		out := make([]any, len(t.values))
		for i, v := range t.values {
			out[i] = v
		}
		return out
	case t.kind == kindList && t.elem.kind == kindEnum:
		var out []any
		for _, v := range variants(t.elem, field) {
			out = append(out, []any{v})
		}
		return out
	}
	if field == "runtimeVersion" || field == "runtime_version" {
		// A runtime version is a version such as 1.2.3.
		if t.kind == kindList {
			return []any{[]any{"1.2.3"}}
		}
		return []any{"1.2.3"}
	}
	if field == "settings" && t.kind == kindScalar {
		// The settings of a filter are equality conditions on a query key an entity extension
		// declares. Only the artifact registry (reservoir, api_version) takes it here: the settings of
		// the artifact storage and the container registry stay in schemaInputSampleGaps.
		return []any{map[string]any{"api_version": "v2"}}
	}
	return []any{sample(t, 1)}
}

func cells(t *inType, stack []string) []cell {
	var out []cell
	for _, f := range t.fields {
		if f.name == "includeEmpty" || f.name == "include_empty" {
			continue
		}
		ft, wrap := f.typ, func(v any) any { return v }
		if ft.kind == kindList {
			ft, wrap = ft.elem, func(v any) any { return []any{v} }
		}
		set := func(vs []map[string]any) []map[string]any {
			out := make([]map[string]any, len(vs))
			for i, v := range vs {
				out[i] = map[string]any{f.name: wrap(v)}
			}
			return out
		}
		name := f.name
		switch {
		case ft.kind != kindObject:
			var vals []map[string]any
			for _, v := range variants(ft, name) {
				vals = append(vals, map[string]any{name: wrap(v)})
			}
			out = append(out, cell{[]string{name}, vals})
		case operatorFilter(ft):
			for _, op := range ft.fields {
				var vals []map[string]any
				for _, v := range variants(op.typ, name) {
					vals = append(vals, map[string]any{name: wrap(map[string]any{op.name: v})})
				}
				out = append(out, cell{[]string{name, op.name}, vals})
			}
		case ft.name == t.name || slices.Contains(stack, ft.name):
			var vals []map[string]any
			for _, l := range leaves(t) {
				vals = append(vals, l.vals...)
			}
			out = append(out, cell{[]string{name}, set(vals)})
		default:
			for _, c := range cells(ft, append(slices.Clone(stack), t.name)) {
				vals := make([]map[string]any, len(c.vals))
				for i, v := range c.vals {
					vals[i] = map[string]any{name: wrap(v)}
				}
				out = append(out, cell{append([]string{name}, c.path...), vals})
			}
		}
	}
	return out
}

// leaves are the cells of an object whose field is a scalar, an enum or an operator filter.
func leaves(t *inType) []cell {
	var out []cell
	for _, f := range t.fields {
		ft := f.typ
		if ft.kind == kindList {
			ft = ft.elem
		}
		switch {
		case ft.kind != kindObject:
			out = append(out, cell{[]string{f.name}, []map[string]any{{f.name: sample(f.typ, 1)}}})
		case operatorFilter(ft):
			out = append(out, cell{[]string{f.name}, []map[string]any{{f.name: operatorSample(ft)}}})
		}
	}
	return out
}

// gqlTypes reads the input types of a GraphQL schema into the model.
type gqlTypes struct {
	schema *ast.Schema
	memo   map[string]*inType
}

func (g gqlTypes) typ(t *ast.Type) *inType {
	if t.Elem != nil {
		return &inType{kind: kindList, elem: g.typ(t.Elem)}
	}
	if m, ok := g.memo[t.NamedType]; ok {
		return m
	}
	def := g.schema.Types[t.NamedType]
	out := &inType{name: t.NamedType, format: t.NamedType}
	g.memo[t.NamedType] = out
	if def == nil {
		return out
	}
	switch def.Kind {
	case ast.Enum:
		out.kind = kindEnum
		for _, v := range def.EnumValues {
			out.values = append(out.values, v.Name)
		}
	case ast.InputObject:
		out.kind = kindObject
		out.oneOf = def.Directives.ForName("oneOf") != nil
		for _, f := range def.Fields {
			out.fields = append(out.fields, inField{name: f.Name, typ: g.typ(f.Type), required: f.Type.NonNull && f.DefaultValue == nil})
		}
	case ast.Scalar, ast.Object, ast.Interface, ast.Union:
	}
	return out
}

// restTypes reads the schemas of an OpenAPI document into the model.
type restTypes struct {
	schemas map[string]any
	memo    map[string]*inType
}

func (r restTypes) ref(ref string) *inType {
	name := ref[strings.LastIndex(ref, "/")+1:]
	if m, ok := r.memo[name]; ok {
		return m
	}
	out := &inType{name: name}
	r.memo[name] = out
	s, _ := r.schemas[name].(map[string]any)
	r.fill(out, s)
	return out
}

func (r restTypes) typ(s map[string]any) *inType {
	if ref, ok := s["$ref"].(string); ok {
		return r.ref(ref)
	}
	out := &inType{}
	r.fill(out, s)
	return out
}

// fill reads the schema s into out: allOf merges the fields of its parts, anyOf and oneOf take
// the first part that is not null.
func (r restTypes) fill(out *inType, s map[string]any) {
	if all, ok := s["allOf"].([]any); ok {
		out.kind = kindObject
		for _, p := range all {
			part := r.typ(p.(map[string]any))
			out.fields = append(out.fields, part.fields...)
		}
	}
	for _, key := range []string{"anyOf", "oneOf"} {
		alts, ok := s[key].([]any)
		if !ok {
			continue
		}
		for _, a := range alts {
			m := a.(map[string]any)
			if m["type"] == "null" {
				continue
			}
			alt := r.typ(m)
			name := out.name
			*out = *alt
			if name != "" {
				out.name = name
			}
			return
		}
	}
	if vals, ok := s["enum"].([]any); ok {
		out.kind = kindEnum
		for _, v := range vals {
			if str, ok := v.(string); ok {
				out.values = append(out.values, str)
			}
		}
		if len(out.values) > 0 {
			return
		}
		out.kind = kindScalar
	}
	switch s["type"] {
	case "array":
		out.kind = kindList
		items, _ := s["items"].(map[string]any)
		out.elem = r.typ(items)
	case "object":
		out.kind = kindObject
	case "string":
		out.format, _ = s["format"].(string)
		out.kind = kindScalar
		if out.format == "" {
			out.format = "string"
			if out.name != "" {
				out.format = out.name
			}
		}
	case "integer", "number", "boolean":
		out.kind = kindScalar
		out.format, _ = s["type"].(string)
	}
	if props, ok := s["properties"].(map[string]any); ok {
		out.kind = kindObject
		required := map[string]bool{}
		if req, ok := s["required"].([]any); ok {
			for _, n := range req {
				required[n.(string)] = true
			}
		}
		for _, n := range sortedKeys(props) {
			out.fields = append(out.fields, inField{name: n, typ: r.typ(props[n].(map[string]any)), required: required[n]})
		}
		out.oneOf = s["minProperties"] == 1 && s["maxProperties"] == 1
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
