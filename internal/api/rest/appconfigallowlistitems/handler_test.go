package appconfigallowlistitemsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/appconfigallowlistitems/gen"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
)

func TestRankFilterKeepsEqualsAndNotEquals(t *testing.T) {
	eq, ne := 100, 200
	f, err := globalFilter(gen.AdminAppConfigAllowListItemFilter{Rank: &gen.IntFilter{Equals: &eq, NotEquals: &ne}})
	if err != nil || f.Rank == nil || f.Rank.Equals == nil || *f.Rank.Equals != 100 || f.Rank.NotEquals == nil || *f.Rank.NotEquals != 200 {
		t.Fatalf("filter = %+v, %v", f.Rank, err)
	}
}

func TestEmptyNestedListsSetNoCondition(t *testing.T) {
	empty := []gen.AdminAppConfigAllowListItemFilter{}
	f, err := globalFilter(gen.AdminAppConfigAllowListItemFilter{AND: &empty, OR: &empty, NOT: &empty})
	if err != nil || f.And != nil || f.Or != nil || f.Not != nil {
		t.Fatalf("filter = %+v, %v", f, err)
	}
}

func TestRankOutOfInt32RangeIsRejected(t *testing.T) {
	big := 1 << 40
	if _, err := globalFilter(gen.AdminAppConfigAllowListItemFilter{Rank: &gen.IntFilter{Equals: &big}}); err == nil {
		t.Fatal("a rank filter outside the int32 range was accepted")
	}
	if _, err := updateInput(gen.UpdateAppConfigAllowListItemInput{Rank: big}); err == nil {
		t.Fatal("an update rank outside the int32 range was accepted")
	}
}

func TestResponseScopeTypeIsDeclaredEnumValue(t *testing.T) {
	for _, st := range []appconfig.ScopeType{appconfig.ScopePublic, appconfig.ScopeDomain, appconfig.ScopeUser} {
		got := response(appconfig.AllowListItem{ScopeType: st}).ScopeType
		if got != gen.Public && got != gen.Domain && got != gen.User {
			t.Errorf("scope type %q is outside the declared enum", got)
		}
	}
}
