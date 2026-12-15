package appconfigfragmentsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/appconfigfragments/gen"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
)

func TestResponseScopeTypeIsTheDeclaredEnumValue(t *testing.T) {
	want := map[appconfig.ScopeType]gen.AppConfigScopeType{
		appconfig.ScopePublic: gen.Public, appconfig.ScopeDomain: gen.Domain, appconfig.ScopeUser: gen.User,
	}
	for st, w := range want {
		if got := response(appconfig.Fragment{ScopeType: st}).ScopeType; got != w {
			t.Errorf("scope type %q = %q, want %q", st, got, w)
		}
	}
}

func TestScopeTypeFilterRejectsAValueOutsideTheEnum(t *testing.T) {
	bad := gen.AppConfigScopeType("galaxy")
	if _, err := adminFilter(gen.AdminAppConfigFragmentFilter{ScopeType: &gen.AppConfigScopeTypeEnumFilter{Equals: &bad}}); err == nil {
		t.Fatal("a scope type outside the enum was accepted")
	}
}
