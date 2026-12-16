package bootstrapscriptsrest

import (
	"errors"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/bootstrapscripts/gen"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestScopedSearchNeedsAUser(t *testing.T) {
	_, err := (&Handler{}).ScopedSearchBootstrapScripts(t.Context(), gen.ScopedSearchBootstrapScriptsRequestObject{Body: &gen.ScopedSearchBootstrapScriptsJSONRequestBody{}})
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an empty scope: %v, want invalid input", err)
	}
}

func TestMySearchNeedsAnActingUser(t *testing.T) {
	_, err := (&Handler{}).MySearchBootstrapScripts(t.Context(), gen.MySearchBootstrapScriptsRequestObject{})
	if !errors.Is(err, errcode.Unauthorized) {
		t.Fatalf("no acting user: %v, want unauthorized", err)
	}
}

func TestFilterKeepsTheDefaultAndNests(t *testing.T) {
	yes := true
	inner := []gen.ScopedBootstrapScriptFilter{{IsDefault: &yes}}
	got, err := scopedFilter(gen.ScopedBootstrapScriptFilter{OR: &inner})
	if err != nil || len(got.Or) != 1 || got.Or[0].IsDefault == nil || !*got.Or[0].IsDefault {
		t.Fatalf("filter = %+v, %v; want the nested is_default", got, err)
	}
}
