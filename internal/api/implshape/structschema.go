package implshape

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// schemaNode is a JSON Schema node of a Go type.
type schemaNode struct {
	Type                 string                 `json:"type,omitempty"`
	Description          string                 `json:"description,omitempty"`
	Properties           map[string]*schemaNode `json:"properties,omitempty"`
	Required             []string               `json:"required,omitempty"`
	Items                *schemaNode            `json:"items,omitempty"`
	AdditionalProperties json.RawMessage        `json:"additionalProperties,omitempty"`
}

// structSchema returns the JSON Schema of the struct type of v.
func structSchema[T any](v T) (json.RawMessage, error) {
	t := reflect.TypeOf(v)
	if t == nil || t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("a shape is built from a struct, not %v", t)
	}
	n, err := nodeOf(t)
	if err != nil {
		return nil, err
	}
	return json.Marshal(n)
}

func nodeOf(t reflect.Type) (*schemaNode, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Implements(reflect.TypeFor[json.Marshaler]()) || t.Implements(reflect.TypeFor[json.Unmarshaler]()) ||
		reflect.PointerTo(t).Implements(reflect.TypeFor[json.Unmarshaler]()) {
		return nil, fmt.Errorf("%v has its own JSON form, which a shape cannot describe", t)
	}
	switch t.Kind() {
	case reflect.String:
		return &schemaNode{Type: "string"}, nil
	case reflect.Bool:
		return &schemaNode{Type: "boolean"}, nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return &schemaNode{Type: "integer"}, nil
	case reflect.Float32, reflect.Float64:
		return &schemaNode{Type: "number"}, nil
	case reflect.Slice, reflect.Array:
		items, err := nodeOf(t.Elem())
		if err != nil {
			return nil, err
		}
		return &schemaNode{Type: "array", Items: items}, nil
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
		return &schemaNode{Type: "object", AdditionalProperties: raw}, nil
	case reflect.Struct:
		return structNode(t)
	case reflect.Invalid, reflect.Uintptr, reflect.Complex64, reflect.Complex128, reflect.Chan,
		reflect.Func, reflect.Interface, reflect.Pointer, reflect.UnsafePointer:
	}
	return nil, fmt.Errorf("%v: the type has no JSON Schema form", t)
}

func structNode(t reflect.Type) (*schemaNode, error) {
	n := &schemaNode{
		Type:                 "object",
		Properties:           map[string]*schemaNode{},
		AdditionalProperties: json.RawMessage(`false`),
	}
	for i := range t.NumField() {
		f := t.Field(i)
		if f.Anonymous {
			return nil, fmt.Errorf("%v.%s: an embedded field is not supported", t, f.Name)
		}
		if !f.IsExported() {
			continue
		}
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		child, err := nodeOf(f.Type)
		if err != nil {
			return nil, fmt.Errorf("%v.%s: %w", t, f.Name, err)
		}
		child.Description = f.Tag.Get("desc")
		n.Properties[name] = child
		optional := f.Type.Kind() == reflect.Pointer ||
			strings.Contains(","+opts+",", ",omitempty,") || strings.Contains(","+opts+",", ",omitzero,")
		if !optional {
			n.Required = append(n.Required, name)
		}
	}
	return n, nil
}
