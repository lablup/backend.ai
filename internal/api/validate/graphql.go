package validate

import (
	"context"
	"reflect"

	"github.com/99designs/gqlgen/graphql"
)

// FieldMiddleware returns the gqlgen field middleware (srv.AroundFields): it checks the
// input arguments of a field after they are decoded and before the resolver runs. An
// input object is checked with Struct and a list of them with List; a scalar, an enum and
// a list of scalars are skipped.
func (v *Validator) FieldMiddleware() graphql.FieldMiddleware {
	return func(ctx context.Context, next graphql.Resolver) (any, error) {
		if fc := graphql.GetFieldContext(ctx); fc != nil {
			for _, arg := range fc.Args {
				if err := v.argument(arg); err != nil {
					return nil, err
				}
			}
		}
		return next(ctx)
	}
}

func (v *Validator) argument(arg any) error {
	rv := reflect.ValueOf(arg)
	for rv.Kind() == reflect.Pointer && !rv.IsNil() {
		rv = rv.Elem()
	}
	switch {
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
