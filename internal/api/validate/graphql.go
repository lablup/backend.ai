package validate

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/go-playground/validator/v10"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// FieldMiddleware returns the gqlgen field middleware (srv.AroundFields): it checks the
// input arguments of a field after they are decoded and before the resolver runs. An
// input object is checked with Struct and a list of them with List; a scalar, an enum and
// a list of scalars are skipped.
func (v *Validator) FieldMiddleware() graphql.FieldMiddleware {
	return func(ctx context.Context, next graphql.Resolver) (any, error) {
		if fc := graphql.GetFieldContext(ctx); fc != nil {
			if err := v.listRules(fc); err != nil {
				return nil, err
			}
			for _, arg := range fc.Args {
				if err := v.argument(arg); err != nil {
					return nil, err
				}
			}
		}
		return next(ctx)
	}
}

// listRules checks the rule of each list argument: its `@goTag(key: "validate")` in the schema,
// such as `min=1,max=100`, applied to the list itself. The elements are checked by argument.
func (v *Validator) listRules(fc *graphql.FieldContext) error {
	if fc.Field.Definition == nil {
		return nil
	}
	var fields []FieldError
	for _, def := range fc.Field.Definition.Arguments {
		tag := argumentTag(def)
		arg := fc.Args[def.Name]
		if tag == "" || arg == nil {
			continue
		}
		err := v.varTag(arg, tag)
		list, ok := err.(validator.ValidationErrors)
		if err != nil && !ok {
			return fmt.Errorf("validate argument %s: %w", def.Name, err)
		}
		for _, fe := range list {
			fields = append(fields, FieldError{Field: def.Name, Rule: fe.Tag(), Param: fe.Param()})
		}
	}
	if len(fields) == 0 {
		return nil
	}
	return errcode.NewSystem(Domain, Operation, errcode.InvalidInput).WithMsg("invalid input").Wrap(&Error{Fields: fields})
}

// argumentTag returns the value of the `@goTag(key: "validate")` of an argument.
func argumentTag(def *ast.ArgumentDefinition) string {
	for _, dir := range def.Directives {
		if dir.Name != "goTag" {
			continue
		}
		key, value := dir.Arguments.ForName("key"), dir.Arguments.ForName("value")
		if key != nil && value != nil && key.Value.Raw == "validate" {
			return value.Value.Raw
		}
	}
	return ""
}

func (v *Validator) argument(arg any) error {
	rv := reflect.ValueOf(arg)
	for rv.Kind() == reflect.Pointer && !rv.IsNil() {
		rv = rv.Elem()
	}
	switch {
	case rv.Kind() == reflect.Struct && rv.Type() == reflect.TypeFor[time.Time]():
		// A DateTime argument is a scalar: Struct refuses a time.Time.
		return nil
	case rv.Kind() == reflect.Struct:
		return v.Struct(arg)
	case rv.Kind() == reflect.Slice && isStruct(rv.Type().Elem()):
		return v.List(arg)
	}
	return nil
}

func isStruct(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t.Kind() == reflect.Struct
}
