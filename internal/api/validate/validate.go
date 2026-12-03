package validate

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/go-playground/validator/v10"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// Domain and Operation make the error_code of an input validation failure.
	Domain    errcode.ErrorDomain = "request"
	Operation errcode.Operation   = "validate"

	// RuleNUL is the rule of a string that contains a NUL character.
	RuleNUL = "nul"

	message = "invalid input"
)

// FieldError is one field that broke one rule.
type FieldError struct {
	// Field is the path of the field in the input: JSON names, `[index]` for a list
	// element, `[*]` for a map value.
	Field string `json:"field"`
	// Rule is the tag that failed, for example min, max, email.
	Rule string `json:"rule"`
	// Param is the parameter of the rule, for example 64 for max.
	Param string `json:"param,omitempty"`
}

// Error lists the fields of an input that broke a rule. It carries no value of the input.
type Error struct {
	Fields []FieldError
}

func (e *Error) Error() string {
	parts := make([]string, len(e.Fields))
	for i, f := range e.Fields {
		parts[i] = f.Field + " " + f.Rule
		if f.Param != "" {
			parts[i] += "=" + f.Param
		}
	}
	return "invalid input: " + strings.Join(parts, ", ")
}

// Validator checks the `validate` tags of an input.
type Validator struct {
	v *validator.Validate
}

// New returns a Validator whose field names are the JSON names.
func New() *Validator {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(jsonName)
	return &Validator{v: v}
}

// jsonName is the JSON name of a struct field, or its Go name when it has none.
func jsonName(f reflect.StructField) string {
	name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "-" || name == "" {
		return f.Name
	}
	return name
}

// Check checks the tags and the NUL rule of in, under the path prefix. in is a struct, a
// pointer to a struct, or a list or map of them; any other value gets the NUL rule only.
// It returns nil when no rule is broken, else an errcode.InvalidInput that wraps an *Error.
func (v *Validator) Check(prefix string, in any) error {
	return fail(v.collect(prefix, in))
}

func (v *Validator) collect(prefix string, in any) []FieldError {
	rv := reflect.ValueOf(in)
	return append(v.tagFailures(prefix, rv), nulFailures(prefix, rv)...)
}

// fail returns the error of the failures, or nil without one. The failures are sorted
// by field and rule, so the order does not depend on the field order of a generated type.
func fail(fields []FieldError) error {
	if len(fields) == 0 {
		return nil
	}
	slices.SortFunc(fields, func(a, b FieldError) int {
		return cmp.Or(cmp.Compare(a.Field, b.Field), cmp.Compare(a.Rule, b.Rule))
	})
	fields = slices.Compact(fields)
	return errcode.NewSystem(Domain, Operation, errcode.InvalidInput).WithMsg(message).Wrap(&Error{Fields: fields})
}

func (v *Validator) tagFailures(prefix string, rv reflect.Value) []FieldError {
	rv = indirect(rv)
	switch rv.Kind() {
	case reflect.Struct:
		return v.structFailures(prefix, rv)
	case reflect.Slice, reflect.Array:
		var out []FieldError
		for i := range rv.Len() {
			out = append(out, v.tagFailures(prefix+"["+strconv.Itoa(i)+"]", rv.Index(i))...)
		}
		return out
	case reflect.Map:
		var out []FieldError
		for iter := rv.MapRange(); iter.Next(); {
			out = append(out, v.tagFailures(prefix+"[*]", iter.Value())...)
		}
		return out
	}
	return nil
}

func (v *Validator) structFailures(prefix string, rv reflect.Value) []FieldError {
	err := v.v.Struct(rv.Interface())
	if err == nil {
		return nil
	}
	list, ok := err.(validator.ValidationErrors)
	if !ok {
		return []FieldError{{Field: prefix, Rule: "invalid"}}
	}
	out := make([]FieldError, 0, len(list))
	for _, fe := range list {
		out = append(out, FieldError{Field: join(prefix, fieldPath(fe.Namespace())), Rule: fe.Tag(), Param: fe.Param()})
	}
	return out
}

// indirect follows pointers and interfaces. A nil one gives the zero Value.
func indirect(rv reflect.Value) reflect.Value {
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return reflect.Value{}
		}
		rv = rv.Elem()
	}
	return rv
}

func join(prefix, path string) string {
	switch {
	case prefix == "":
		return path
	case path == "":
		return prefix
	case strings.HasPrefix(path, "["):
		return prefix + path
	}
	return prefix + "." + path
}

// fieldPath turns a namespace of the validator (`Type.parts[0].label`) into the field
// path (`parts[0].label`). A map key is input, so the path stops at a map index and
// shows `[*]`.
func fieldPath(namespace string) string {
	_, path, found := strings.Cut(namespace, ".")
	if !found {
		return ""
	}
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		if path[i] != '[' {
			b.WriteByte(path[i])
			continue
		}
		end := strings.IndexByte(path[i:], ']')
		if end < 0 {
			b.WriteString("[*]")
			break
		}
		if _, err := strconv.Atoi(path[i+1 : i+end]); err != nil {
			b.WriteString("[*]")
			break
		}
		b.WriteString(path[i : i+end+1])
		i += end
	}
	return b.String()
}

// nulFailures reports every string of rv that contains a NUL character. Postgres rejects
// such a string, which would be a 5xx.
func nulFailures(prefix string, rv reflect.Value) []FieldError {
	rv = indirect(rv)
	switch rv.Kind() {
	case reflect.String:
		if strings.ContainsRune(rv.String(), 0) {
			return []FieldError{{Field: prefix, Rule: RuleNUL}}
		}
	case reflect.Struct:
		var out []FieldError
		for i := range rv.NumField() {
			f := rv.Type().Field(i)
			if f.IsExported() {
				out = append(out, nulFailures(join(prefix, jsonName(f)), rv.Field(i))...)
			}
		}
		return out
	case reflect.Slice, reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return nil
		}
		var out []FieldError
		for i := range rv.Len() {
			out = append(out, nulFailures(prefix+"["+strconv.Itoa(i)+"]", rv.Index(i))...)
		}
		return out
	case reflect.Map:
		var out []FieldError
		for iter := rv.MapRange(); iter.Next(); {
			out = append(out, nulFailures(prefix+"[*]", iter.Key())...)
			out = append(out, nulFailures(prefix+"[*]", iter.Value())...)
		}
		return out
	}
	return nil
}
