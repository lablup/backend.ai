package entityext

import (
	"bytes"
	"encoding"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

// structShape is the Shape of a Go struct. The JSON Schema and the validation come from the
// same field list, so they agree.
type structShape struct {
	typ    reflect.Type
	fields []field
	schema json.RawMessage
	// strict decodes a value that passed the walk into the struct and applies its rules.
	strict func(raw json.RawMessage) FieldErrors
}

// field is a field of a struct that appears in the JSON form.
type field struct {
	name     string
	typ      reflect.Type
	optional bool
	desc     string
	def      json.RawMessage
	enum     []json.RawMessage
}

// NewShape builds the Shape of the struct T. A field is named by its `json` tag and is
// required unless the tag has `omitempty` or `omitzero` or the field is a pointer. The tags
// `description:"..."`, `default:"..."` and `enum:"a,b"` (a string, a number or a boolean
// field) go into the JSON Schema, and the enum is checked on a write; a default is
// information for the client and is not applied. A field of a struct type is an object that
// rejects an unknown field. The types are string, bool, the integers, the floats, a slice, a
// map with string keys, a struct and a pointer to one of them; a type with its own JSON form
// and an embedded field are not supported. A pointer, a slice and a map accept null, which is
// how a nil value encodes. rules checks what the tags cannot and may be nil.
func NewShape[T any](rules func(T) FieldErrors) (Shape, error) {
	var zero T
	t := reflect.TypeOf(zero)
	if t == nil || t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("a shape is built from a struct, not %v", t)
	}
	fields, err := fieldsOf(t)
	if err != nil {
		return nil, err
	}
	node, err := structNode(t)
	if err != nil {
		return nil, err
	}
	schema, err := json.Marshal(node)
	if err != nil {
		return nil, err
	}
	s := &structShape{typ: t, fields: fields, schema: schema}
	s.strict = func(raw json.RawMessage) FieldErrors {
		var v T
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&v); err != nil {
			return FieldErrors{{Rule: "invalid", Msg: "does not match the shape"}}
		}
		if rules == nil {
			return nil
		}
		return rules(v)
	}
	return s, nil
}

func (s *structShape) Schema() json.RawMessage { return slices.Clone(s.schema) }

func (s *structShape) Properties() []Property {
	props := make([]Property, 0, len(s.fields))
	for _, f := range s.fields {
		props = append(props, Property{Name: f.name, Type: schemaType(f.typ)})
	}
	slices.SortFunc(props, func(a, b Property) int { return strings.Compare(a.Name, b.Name) })
	return props
}

func (s *structShape) Validate(raw json.RawMessage) error {
	w := &walker{}
	w.check("", s.typ, raw, nil)
	if len(w.errs) == 0 {
		w.errs = s.strict(raw)
	}
	if len(w.errs) == 0 {
		return nil
	}
	return w.errs
}

// fieldsOf lists the fields of the struct t in the JSON form.
func fieldsOf(t reflect.Type) ([]field, error) {
	var out []field
	seen := map[string]bool{}
	for i := range t.NumField() {
		sf := t.Field(i)
		if sf.Anonymous {
			return nil, fmt.Errorf("%v.%s: an embedded field is not supported", t, sf.Name)
		}
		if !sf.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(sf.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = sf.Name
		}
		if seen[name] {
			return nil, fmt.Errorf("%v.%s: the name %q is used twice", t, sf.Name, name)
		}
		seen[name] = true
		f := field{
			name: name,
			typ:  sf.Type,
			optional: sf.Type.Kind() == reflect.Pointer ||
				strings.Contains(","+opts+",", ",omitempty,") || strings.Contains(","+opts+",", ",omitzero,"),
			desc: sf.Tag.Get("description"),
		}
		if err := f.readTags(sf.Tag); err != nil {
			return nil, fmt.Errorf("%v.%s: %w", t, sf.Name, err)
		}
		out = append(out, f)
	}
	return out, nil
}

// readTags reads the `default` and `enum` tags into JSON values of the field type.
func (f *field) readTags(tag reflect.StructTag) error {
	leaf := f.typ
	for leaf.Kind() == reflect.Pointer {
		leaf = leaf.Elem()
	}
	if enum, ok := tag.Lookup("enum"); ok {
		for _, item := range strings.Split(enum, ",") {
			v, err := leafJSON(leaf, item)
			if err != nil {
				return fmt.Errorf("enum: %w", err)
			}
			f.enum = append(f.enum, v)
		}
	}
	if def, ok := tag.Lookup("default"); ok {
		v, err := leafJSON(leaf, def)
		if err != nil {
			return fmt.Errorf("default: %w", err)
		}
		if f.enum != nil && !slices.ContainsFunc(f.enum, func(e json.RawMessage) bool { return bytes.Equal(e, v) }) {
			return fmt.Errorf("default %q is not in the enum", def)
		}
		f.def = v
	}
	return nil
}

// leafJSON parses s as a value of the leaf type t (string, bool, integer or float) and
// returns it as JSON.
func leafJSON(t reflect.Type, s string) (json.RawMessage, error) {
	v := reflect.New(t).Elem()
	switch t.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return nil, fmt.Errorf("%q is not a boolean", s)
		}
		v.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || v.OverflowInt(n) {
			return nil, fmt.Errorf("%q is not a %v", s, t)
		}
		v.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil || v.OverflowUint(n) {
			return nil, fmt.Errorf("%q is not a %v", s, t)
		}
		v.SetUint(n)
	case reflect.Float32, reflect.Float64:
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || v.OverflowFloat(n) {
			return nil, fmt.Errorf("%q is not a %v", s, t)
		}
		v.SetFloat(n)
	case reflect.Invalid, reflect.Uintptr, reflect.Complex64, reflect.Complex128, reflect.Array,
		reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice,
		reflect.Struct, reflect.UnsafePointer:
		return nil, fmt.Errorf("a default or an enum needs a string, number or boolean field, not %v", t)
	}
	return json.Marshal(v.Interface())
}

// schemaNode is a JSON Schema node of a Go type.
type schemaNode struct {
	Type                 json.RawMessage        `json:"type,omitempty"`
	Description          string                 `json:"description,omitempty"`
	Default              json.RawMessage        `json:"default,omitempty"`
	Enum                 []json.RawMessage      `json:"enum,omitempty"`
	Properties           map[string]*schemaNode `json:"properties,omitempty"`
	Required             []string               `json:"required,omitempty"`
	Items                *schemaNode            `json:"items,omitempty"`
	AdditionalProperties json.RawMessage        `json:"additionalProperties,omitempty"`
}

func typeName(name string) json.RawMessage {
	raw, _ := json.Marshal(name)
	return raw
}

// nullable is a type that also accepts null: a nil pointer, slice or map encodes as null.
func nullable(name string) json.RawMessage {
	raw, _ := json.Marshal([]string{name, "null"})
	return raw
}

// schemaType is the JSON Schema type of a Go type, without null.
func schemaType(t reflect.Type) string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return "integer"
	case reflect.Float32, reflect.Float64:
		return "number"
	case reflect.Slice, reflect.Array:
		return "array"
	case reflect.Map, reflect.Struct:
		return "object"
	case reflect.Invalid, reflect.Uintptr, reflect.Complex64, reflect.Complex128, reflect.Chan,
		reflect.Func, reflect.Interface, reflect.Pointer, reflect.UnsafePointer:
	}
	return ""
}

func nodeOf(t reflect.Type) (*schemaNode, error) {
	isPointer := false
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
		isPointer = true
	}
	n, err := nodeOfElem(t)
	if err == nil && isPointer {
		n.Type = nullable(schemaType(t))
	}
	return n, err
}

func nodeOfElem(t reflect.Type) (*schemaNode, error) {
	pt := reflect.PointerTo(t)
	if t.Implements(reflect.TypeFor[json.Marshaler]()) || pt.Implements(reflect.TypeFor[json.Unmarshaler]()) ||
		t.Implements(reflect.TypeFor[encoding.TextMarshaler]()) || pt.Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		return nil, fmt.Errorf("%v has its own JSON form, which a shape cannot describe", t)
	}
	switch t.Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return &schemaNode{Type: typeName(schemaType(t))}, nil
	case reflect.Slice, reflect.Array:
		items, err := nodeOf(t.Elem())
		if err != nil {
			return nil, err
		}
		return &schemaNode{Type: nullable("array"), Items: items}, nil
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			return nil, fmt.Errorf("%v: a map key must be a string", t)
		}
		val, err := nodeOf(t.Elem())
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(val)
		if err != nil {
			return nil, err
		}
		return &schemaNode{Type: nullable("object"), AdditionalProperties: raw}, nil
	case reflect.Struct:
		return structNode(t)
	case reflect.Invalid, reflect.Uintptr, reflect.Complex64, reflect.Complex128, reflect.Chan,
		reflect.Func, reflect.Interface, reflect.Pointer, reflect.UnsafePointer:
	}
	return nil, fmt.Errorf("%v: the type has no JSON Schema form", t)
}

func structNode(t reflect.Type) (*schemaNode, error) {
	fields, err := fieldsOf(t)
	if err != nil {
		return nil, err
	}
	n := &schemaNode{
		Type:                 typeName("object"),
		Properties:           map[string]*schemaNode{},
		AdditionalProperties: json.RawMessage(`false`),
	}
	for _, f := range fields {
		child, err := nodeOf(f.typ)
		if err != nil {
			return nil, fmt.Errorf("%v.%s: %w", t, f.name, err)
		}
		child.Description = f.desc
		child.Default = f.def
		child.Enum = f.enum
		if f.enum != nil && f.typ.Kind() == reflect.Pointer {
			// A pointer accepts null, so the enum lists it too.
			child.Enum = append(slices.Clone(f.enum), json.RawMessage("null"))
		}
		n.Properties[f.name] = child
		if !f.optional {
			n.Required = append(n.Required, f.name)
		}
	}
	return n, nil
}

// walker checks a JSON value against a Go type and collects the field errors.
type walker struct {
	errs FieldErrors
}

func (w *walker) add(path, rule, msg string) {
	w.errs = append(w.errs, FieldError{Path: path, Rule: rule, Msg: msg})
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// check walks raw against t. enum is the enum of the field that holds the value.
func (w *walker) check(path string, t reflect.Type, raw json.RawMessage, enum []json.RawMessage) {
	acceptsNull := false
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
		acceptsNull = true
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		if !acceptsNull && t.Kind() != reflect.Slice && t.Kind() != reflect.Map {
			w.add(path, "type", "must not be null")
		}
		return
	}
	switch t.Kind() {
	case reflect.Struct:
		w.checkStruct(path, t, raw)
	case reflect.Slice, reflect.Array:
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			w.add(path, "type", "must be an array")
			return
		}
		for i, item := range items {
			w.check(path+"["+strconv.Itoa(i)+"]", t.Elem(), item, nil)
		}
	case reflect.Map:
		var members map[string]json.RawMessage
		if err := json.Unmarshal(raw, &members); err != nil {
			w.add(path, "type", "must be an object")
			return
		}
		for _, k := range slices.Sorted(maps.Keys(members)) {
			w.check(join(path, k), t.Elem(), members[k], nil)
		}
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		w.checkLeaf(path, t, raw, enum)
	case reflect.Invalid, reflect.Uintptr, reflect.Complex64, reflect.Complex128, reflect.Chan,
		reflect.Func, reflect.Interface, reflect.Pointer, reflect.UnsafePointer:
		w.add(path, "invalid", "does not match the shape")
	}
}

func (w *walker) checkStruct(path string, t reflect.Type, raw json.RawMessage) {
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil {
		w.add(path, "type", "must be an object")
		return
	}
	fields, err := fieldsOf(t)
	if err != nil {
		w.add(path, "invalid", "does not match the shape")
		return
	}
	known := make(map[string]bool, len(fields))
	for _, f := range fields {
		known[f.name] = true
	}
	for _, k := range slices.Sorted(maps.Keys(members)) {
		if !known[k] {
			w.add(join(path, k), "unknown", "is not a known field")
		}
	}
	for _, f := range fields {
		v, ok := members[f.name]
		if !ok {
			if !f.optional {
				w.add(join(path, f.name), "required", "is required")
			}
			continue
		}
		w.check(join(path, f.name), f.typ, v, f.enum)
	}
}

func (w *walker) checkLeaf(path string, t reflect.Type, raw json.RawMessage, enum []json.RawMessage) {
	v := reflect.New(t)
	if err := json.Unmarshal(raw, v.Interface()); err != nil {
		w.add(path, "type", "must be of the type "+schemaType(t))
		return
	}
	if t.Kind() == reflect.String && unstorableEscape(raw) {
		w.add(path, "invalid", "contains a character that cannot be stored")
		return
	}
	if enum == nil {
		return
	}
	canonical, err := json.Marshal(v.Elem().Interface())
	if err != nil || !slices.ContainsFunc(enum, func(e json.RawMessage) bool { return bytes.Equal(e, canonical) }) {
		w.add(path, "enum", "is not one of the allowed values")
	}
}
