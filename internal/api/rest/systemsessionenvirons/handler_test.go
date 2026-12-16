package systemsessionenvironsrest

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/systemsessionenvirons/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestValueSourcesListsTheNine(t *testing.T) {
	res, err := (&Handler{}).ListSystemSessionEnvironValueSources(t.Context(), gen.ListSystemSessionEnvironValueSourcesRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	list, ok := res.(gen.ListSystemSessionEnvironValueSources200JSONResponse)
	if !ok || len(list.Items) != 9 || list.Items[0] != "session_id" {
		t.Fatalf("value sources = %+v", res)
	}
}

func TestScopedSearchNeedsAScope(t *testing.T) {
	_, err := (&Handler{}).ScopedSearchSystemSessionEnvirons(t.Context(), gen.ScopedSearchSystemSessionEnvironsRequestObject{Body: &gen.ScopedSearchSystemSessionEnvironsJSONRequestBody{}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an empty scope: %v, want invalid input", err)
	}
}

func TestStateFilterRejectsAValueOutsideTheEnum(t *testing.T) {
	bad := gen.SystemSessionEnvironState("gone")
	if _, err := adminFilter(gen.AdminSystemSessionEnvironFilter{State: &gen.SystemSessionEnvironStateEnumFilter{Equals: &bad}}); err == nil {
		t.Fatal("a state outside the enum was accepted")
	}
}
