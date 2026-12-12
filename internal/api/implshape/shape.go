// Package implshape builds the implementation.Shape of an implementation: from the Go struct
// of a built-in (NewStruct) or from the JSON Schema of a plugin (NewSchema). The JSON Schema
// is checked with github.com/santhosh-tekuri/jsonschema/v6, which reads no file or URL.
package implshape

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/lablup/backend.ai/internal/domain/implementation"
)

type shape struct {
	schema   json.RawMessage
	compiled *jsonschema.Schema
	props    []implementation.Property
	// strict decodes the value into the struct of a Go shape and applies its rules.
	strict func(raw json.RawMessage) implementation.FieldErrors
}

func (s *shape) Schema() json.RawMessage               { return s.schema }
func (s *shape) Properties() []implementation.Property { return slices.Clone(s.props) }

func (s *shape) Validate(raw json.RawMessage) error {
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return implementation.FieldErrors{{Rule: "invalid", Msg: "not valid JSON"}}
	}
	if err := s.compiled.Validate(inst); err != nil {
		return schemaErrors(err)
	}
	if s.strict != nil {
		if errs := s.strict(raw); len(errs) > 0 {
			return errs
		}
	}
	return nil
}

// NewSchema builds the Shape of a plugin from a JSON Schema. The schema is an object
// schema (`type: object`) with `additionalProperties: false`, so an unknown field is
// rejected, and references nothing outside itself. `format` is an annotation and is not
// checked.
func NewSchema(schema json.RawMessage) (implementation.Shape, error) {
	return newShape(schema)
}

func newShape(schema json.RawMessage) (*shape, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return nil, fmt.Errorf("the JSON Schema is not valid JSON: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{})
	const url = "shape.json"
	if err := c.AddResource(url, doc); err != nil {
		return nil, fmt.Errorf("the JSON Schema: %w", err)
	}
	compiled, err := c.Compile(url)
	if err != nil {
		return nil, fmt.Errorf("the JSON Schema: %w", err)
	}
	var top struct {
		Type                 string                     `json:"type"`
		Properties           map[string]json.RawMessage `json:"properties"`
		AdditionalProperties json.RawMessage            `json:"additionalProperties"`
	}
	if err := json.Unmarshal(schema, &top); err != nil || top.Type != "object" {
		return nil, errors.New("the JSON Schema must have the type object")
	}
	if string(bytes.TrimSpace(top.AdditionalProperties)) != "false" {
		return nil, errors.New("the JSON Schema must set additionalProperties to false, so an unknown field is rejected")
	}
	props := make([]implementation.Property, 0, len(top.Properties))
	for name, p := range top.Properties {
		props = append(props, implementation.Property{Name: name, Type: propertyType(p)})
	}
	sort.Slice(props, func(i, j int) bool { return props[i].Name < props[j].Name })
	return &shape{schema: bytes.Clone(schema), compiled: compiled, props: props}, nil
}

// propertyType is the type of a property schema; for a list of types (a nullable field) it is
// the first one that is not null.
func propertyType(p json.RawMessage) string {
	var t struct {
		Type json.RawMessage `json:"type"`
	}
	if err := json.Unmarshal(p, &t); err != nil {
		return ""
	}
	var one string
	if err := json.Unmarshal(t.Type, &one); err == nil {
		return one
	}
	var many []string
	if err := json.Unmarshal(t.Type, &many); err == nil {
		for _, m := range many {
			if m != "null" {
				return m
			}
		}
	}
	return ""
}

// NewStruct builds the Shape of a built-in implementation from its Go struct T. The
// JSON Schema comes from the struct: a field is named by its `json` tag, is required unless
// the tag has `omitempty` or `omitzero` or the field is a pointer, and takes `desc:"..."` as
// its description; a field of a struct type is an object that rejects an unknown field. The
// types are string, bool, the integers, the floats, a slice, a map with string keys, a struct
// and a pointer to one of them. A pointer, a slice and a map accept null, which is how a nil
// value encodes. rules checks what the schema cannot and may be nil.
func NewStruct[T any](rules func(T) implementation.FieldErrors) (implementation.Shape, error) {
	var zero T
	schema, err := structSchema(zero)
	if err != nil {
		return nil, err
	}
	sh, err := newShape(schema)
	if err != nil {
		return nil, err
	}
	sh.strict = func(raw json.RawMessage) implementation.FieldErrors {
		var v T
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&v); err != nil {
			return decodeErrors(err)
		}
		if rules == nil {
			return nil
		}
		return rules(v)
	}
	return sh, nil
}

// decodeErrors turns an error of json.Decoder into a field error. The message holds no value
// of the input.
func decodeErrors(err error) implementation.FieldErrors {
	if te, ok := err.(*json.UnmarshalTypeError); ok {
		return implementation.FieldErrors{{Path: te.Field, Rule: "type", Msg: "cannot hold a " + te.Value}}
	}
	return implementation.FieldErrors{{Rule: "invalid", Msg: "does not match the shape"}}
}

// schemaErrors flattens the error of the JSON Schema validator into field errors. The
// message names the rule that failed and never the value: the validator prints the value of
// a `pattern`, `format` or `minimum` failure, so its text is not used.
func schemaErrors(err error) implementation.FieldErrors {
	verr, ok := err.(*jsonschema.ValidationError)
	if !ok {
		return implementation.FieldErrors{{Rule: "invalid", Msg: "does not match the schema"}}
	}
	var out implementation.FieldErrors
	seen := map[implementation.FieldError]bool{}
	add := func(f implementation.FieldError) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for _, u := range verr.BasicOutput().Errors {
		if u.Error == nil {
			continue
		}
		path := dottedPath(u.InstanceLocation)
		switch k := u.Error.Kind.(type) {
		case *kind.Required:
			for _, name := range k.Missing {
				add(implementation.FieldError{Path: join(path, name), Rule: "required", Msg: "is required"})
			}
		case *kind.AdditionalProperties:
			for _, name := range k.Properties {
				add(implementation.FieldError{Path: join(path, name), Rule: "unknown", Msg: "is not a known field"})
			}
		case *kind.Type:
			add(implementation.FieldError{Path: path, Rule: "type", Msg: "must be of the type " + strings.Join(k.Want, " or ")})
		default:
			rule := "invalid"
			if kp := k.KeywordPath(); len(kp) > 0 {
				rule = kp[len(kp)-1]
			}
			add(implementation.FieldError{Path: path, Rule: rule, Msg: "does not satisfy " + rule})
		}
	}
	if len(out) == 0 {
		out = implementation.FieldErrors{{Rule: "invalid", Msg: "does not match the schema"}}
	}
	return out
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// dottedPath turns the JSON pointer `/a/0/b` into `a[0].b`.
func dottedPath(pointer string) string {
	var sb strings.Builder
	for _, tok := range strings.Split(strings.TrimPrefix(pointer, "/"), "/") {
		if tok == "" {
			continue
		}
		tok = strings.NewReplacer("~1", "/", "~0", "~").Replace(tok)
		if _, err := strconv.Atoi(tok); err == nil {
			sb.WriteString("[" + tok + "]")
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString(".")
		}
		sb.WriteString(tok)
	}
	return sb.String()
}
