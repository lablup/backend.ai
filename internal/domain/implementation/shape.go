package implementation

import (
	"encoding/json"
	"strings"
)

// FieldError is one invalid field of a value. Path is the field path (`a.b[0].c`, empty for
// the value itself).
type FieldError struct {
	Path string `json:"path"`
	// Rule is the rule that failed (`required`, `type`, `pattern`, `unknown`, `invalid`). The
	// message never holds the value of the input.
	Rule string `json:"rule"`
	Msg  string `json:"message"`
}

// FieldErrors is the list of the invalid fields of a value. It is the error a Shape returns.
type FieldErrors []FieldError

func (e FieldErrors) Error() string {
	parts := make([]string, len(e))
	for i, f := range e {
		if f.Path == "" {
			parts[i] = f.Msg
			continue
		}
		parts[i] = f.Path + ": " + f.Msg
	}
	return strings.Join(parts, "; ")
}

// Property is a top-level field of a Shape and its JSON Schema type (`string`, `integer`,
// `number`, `boolean`, `array`, `object`; empty when the schema gives none).
type Property struct {
	Name string
	Type string
}

// Shape is the shape of the `settings` or the `secret` value of one implementation. The
// api layer builds it from a Go struct or a JSON Schema (internal/api/implshape).
type Shape interface {
	// Schema is the JSON Schema of the value.
	Schema() json.RawMessage
	// Properties lists the top-level fields in name order.
	Properties() []Property
	// Validate checks a JSON value against the shape and the rules of the implementation. The
	// error is FieldErrors.
	Validate(raw json.RawMessage) error
}
