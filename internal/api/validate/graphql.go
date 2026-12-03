package validate

import (
	"context"
	"slices"

	"github.com/99designs/gqlgen/graphql"
)

// inputArgument is the name of the argument that holds the input object of an
// operation. Its fields are named without a prefix, as in the REST body; the fields of
// another argument are prefixed with the argument name.
const inputArgument = "input"

// FieldMiddleware returns the gqlgen field middleware (srv.AroundFields): it checks the
// arguments of a field after they are decoded and before the resolver runs, and returns
// the failure as the field error.
func (v *Validator) FieldMiddleware() graphql.FieldMiddleware {
	return func(ctx context.Context, next graphql.Resolver) (any, error) {
		if fc := graphql.GetFieldContext(ctx); fc != nil && len(fc.Args) > 0 {
			var fields []FieldError
			names := make([]string, 0, len(fc.Args))
			for name := range fc.Args {
				names = append(names, name)
			}
			slices.Sort(names)
			for _, name := range names {
				prefix := name
				if name == inputArgument {
					prefix = ""
				}
				fields = append(fields, v.collect(prefix, fc.Args[name])...)
			}
			if err := fail(fields); err != nil {
				return nil, err
			}
		}
		return next(ctx)
	}
}
