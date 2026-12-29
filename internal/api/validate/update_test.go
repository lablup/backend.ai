package validate_test

import (
	"context"
	"fmt"
	"reflect"
	"sync"
	"testing"

	"github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

type updates struct {
	Count patch.Value[int]          `json:"count,omitzero" validate:"omitnil,min=1,max=10"`
	Size  graphql.Omittable[*int64] `json:"size" validate:"omitnil,min=1"`
	Names patch.Value[[]string]     `json:"names,omitzero" validate:"omitnil,min=1,unique,dive,max=3"`
}

func TestUpdateFieldRulesCheckTheSetValue(t *testing.T) {
	v := validate.New()
	zero := int64(0)
	bad := updates{Count: patch.Set(11), Size: graphql.OmittableOf(&zero), Names: patch.Set([]string{"a", "a", "long"})}
	err := v.Struct(bad)
	if err == nil {
		t.Fatal("a set value that breaks the rules passed")
	}
	if err := v.Struct(updates{Count: patch.Set(5), Names: patch.Set([]string{"a"})}); err != nil {
		t.Fatalf("a valid value was rejected: %v", err)
	}
}

type decimalBody struct {
	Weight string              `json:"weight" validate:"decimal"`
	Limit  patch.Value[string] `json:"limit,omitzero" validate:"omitnil,decimal"`
}

// TestRESTDecimalAcceptsWhatTheGraphQLScalarAccepts checks both APIs on the same values.
func TestRESTDecimalAcceptsWhatTheGraphQLScalarAccepts(t *testing.T) {
	v := validate.New()
	for _, s := range []string{"1", "-1", "0.5", "-12.25", "", "1.", ".5", "1e3", " 1", "1,5", "abc", "+1", "1.2.3"} {
		var d scalar.Decimal
		gql := d.UnmarshalGQL(s) == nil
		rest := v.Struct(decimalBody{Weight: s}) == nil
		restPatch := v.Struct(decimalBody{Weight: "1", Limit: patch.Set(s)}) == nil
		if gql != rest || gql != restPatch {
			t.Errorf("%q: GraphQL accepts %v, REST field %v, REST update field %v", s, gql, rest, restPatch)
		}
	}
}

// TestConcurrentValidationOfSeveralInputTypes runs under -race: a request learns a new input type
// (and registers its custom types) while others validate.
func TestConcurrentValidationOfSeveralInputTypes(t *testing.T) {
	v := validate.New()
	inputs := []func() any{
		func() any { return &updates{Count: patch.Set(5)} },
		func() any { return &decimalBody{Weight: "1"} },
		func() any { return &struct{ N patch.Value[bool] }{} },
		func() any { return &struct{ N graphql.Omittable[*int] }{} },
		func() any { return &struct{ N patch.Value[[]int] }{} },
	}
	var wg sync.WaitGroup
	for i := range 400 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = v.Struct(inputs[i%len(inputs)]())
			_ = v.Struct(&struct{ L []patch.Value[int64] }{})
		}()
	}
	wg.Wait()
}

// TestConcurrentListArgumentsAndInputs runs under -race: the rule of a list argument and the check
// of an input object share the validator while it learns new types.
func TestConcurrentListArgumentsAndInputs(t *testing.T) {
	v := validate.New()
	mw := v.FieldMiddleware()
	def := &ast.FieldDefinition{Arguments: ast.ArgumentDefinitionList{{
		Name: "scope",
		Directives: ast.DirectiveList{{Name: "goTag", Arguments: ast.ArgumentList{
			{Name: "key", Value: &ast.Value{Raw: "validate", Kind: ast.StringValue}},
			{Name: "value", Value: &ast.Value{Raw: "min=1,max=100", Kind: ast.StringValue}},
		}}},
	}}}
	// Each goroutine has an input type of its own, so each one registers custom types.
	itemOf := func(i int) any {
		typ := reflect.StructOf([]reflect.StructField{{
			Name: fmt.Sprintf("F%d", i), Type: reflect.TypeFor[patch.Value[int64]](),
			Tag: `json:"n,omitzero" validate:"omitnil,min=1"`,
		}})
		return reflect.New(typ).Interface()
	}
	var wg sync.WaitGroup
	for i := range 400 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fc := &graphql.FieldContext{
				Field: graphql.CollectedField{Field: &ast.Field{Definition: def}},
				Args:  map[string]any{"scope": []any{itemOf(i)}},
			}
			ctx := graphql.WithFieldContext(context.Background(), fc)
			_, _ = mw(ctx, func(context.Context) (any, error) { return nil, nil })
			if i%2 == 0 {
				_ = v.Struct(&struct{ N graphql.Omittable[*int64] }{})
			}
		}()
	}
	wg.Wait()
}
