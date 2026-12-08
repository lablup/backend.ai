package validate

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/99designs/gqlgen/graphql"
	"github.com/go-playground/validator/v10"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// Domain and Operation make the error_code of an input validation failure.
const (
	Domain    errcode.ErrorDomain = "request"
	Operation errcode.Operation   = "validate"
)

// FieldError is one field that broke one rule.
type FieldError struct {
	// Field is the path of the field in the input: JSON names, `[index]` for a list element.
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
		parts[i] = f.Field + " " + f.Rule + "=" + f.Param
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
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		return name
	})
	// An update field that tells an omitted value from null is a struct; the rules check the
	// value it holds, and the empty string while it is omitted or null.
	v.RegisterCustomTypeFunc(func(f reflect.Value) any {
		if s, ok := f.Interface().(patch.Value[string]).Get(); ok {
			return s
		}
		return ""
	}, patch.Value[string]{})
	v.RegisterCustomTypeFunc(func(f reflect.Value) any {
		if s, ok := f.Interface().(graphql.Omittable[*string]).ValueOK(); ok && s != nil {
			return *s
		}
		return ""
	}, graphql.Omittable[*string]{})
	return &Validator{v: v}
}

// Struct checks a struct or a pointer to one (not nil), nested objects and `dive` lists included.
func (v *Validator) Struct(in any) error { return result(v.v.Struct(in)) }

// List checks the elements of a list of structs.
func (v *Validator) List(list any) error { return result(v.v.Var(list, "dive")) }

// result turns the validator error into an errcode.InvalidInput that wraps an *Error. An error that
// is not a validation failure is returned as an internal error.
func result(err error) error {
	list, ok := err.(validator.ValidationErrors)
	if err == nil || !ok {
		if err != nil {
			err = fmt.Errorf("validate input: %w", err)
		}
		return err
	}
	fields := make([]FieldError, len(list))
	for i, fe := range list {
		fields[i] = FieldError{Field: fieldPath(fe.Namespace()), Rule: fe.Tag(), Param: fe.Param()}
	}
	return errcode.NewSystem(Domain, Operation, errcode.InvalidInput).WithMsg("invalid input").Wrap(&Error{Fields: fields})
}

// fieldPath drops the type name and the `Body.` of a REST request object from a namespace.
func fieldPath(namespace string) string {
	if !strings.HasPrefix(namespace, "[") {
		_, namespace, _ = strings.Cut(namespace, ".")
	}
	return strings.TrimPrefix(namespace, "Body.")
}
