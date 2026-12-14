package problem_test

import (
	"fmt"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The field errors of an entity extension value reach data.errors as a validation failure does.
func TestOfCarriesTheFieldErrorsOfAnEntityExtension(t *testing.T) {
	err := fmt.Errorf("create: %w", errcode.NewSystem(entityext.ErrorDomain, errcode.Create, errcode.InvalidInput).
		WithMsg("invalid settings").
		Wrap(entityext.FieldErrors{
			{Path: "settings.proxy.port", Rule: "type", Msg: "must be of the type integer"},
			{Path: "settings.url", Rule: "required", Msg: "is required"},
		}))
	status, body := problem.Of(err)
	if status != 400 || body.Data == nil {
		t.Fatalf("Of = %d %+v", status, body)
	}
	want := []validate.FieldError{{Field: "settings.proxy.port", Rule: "type"}, {Field: "settings.url", Rule: "required"}}
	if len(body.Data.Errors) != 2 || body.Data.Errors[0] != want[0] || body.Data.Errors[1] != want[1] {
		t.Fatalf("errors = %+v", body.Data.Errors)
	}
}

// A 5xx carries no field list.
func TestOfHidesTheFieldErrorsOfAServerError(t *testing.T) {
	err := errcode.NewSystem(entityext.ErrorDomain, errcode.Read, errcode.Internal).
		Wrap(entityext.FieldErrors{{Path: "settings.x", Rule: "type"}})
	if _, body := problem.Of(err); body.Data != nil {
		t.Fatalf("data = %+v", body.Data)
	}
}
