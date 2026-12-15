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

func TestRankFilterKeepsTheRangeOperators(t *testing.T) {
	gt, le := 100, 300
	f, err := globalFilter(gen.AdminAppConfigAllowListItemFilter{Rank: &gen.IntFilter{GreaterThan: &gt, LessThanOrEqual: &le}})
	if err != nil || f.Rank == nil || *f.Rank.GreaterThan != 100 || *f.Rank.LessThanOrEqual != 300 {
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

func TestRankUpdateOutOfInt32RangeIsRejected(t *testing.T) {
	big := 1 << 40
	if _, err := updateInput(gen.UpdateAppConfigAllowListItemInput{Rank: big}); err == nil {
		t.Fatal("an update rank outside the int32 range was accepted")
	}
}

func TestResponseScopeTypeIsTheDeclaredEnumValue(t *testing.T) {
	want := map[appconfig.ScopeType]gen.AppConfigScopeType{
		appconfig.ScopePublic: gen.Public, appconfig.ScopeDomain: gen.Domain, appconfig.ScopeUser: gen.User,
	}
	for st, w := range want {
		if got := response(appconfig.AllowListItem{ScopeType: st}).ScopeType; got != w {
			t.Errorf("scope type %q = %q, want %q", st, got, w)
		}
	}
}

func TestScopeTypeFilterRejectsAValueOutsideTheEnum(t *testing.T) {
	bad := gen.AppConfigScopeType("galaxy")
	list := []gen.AppConfigScopeType{gen.Public, bad}
	for _, f := range []gen.AppConfigScopeTypeEnumFilter{{Equals: &bad}, {In: &list}} {
		if _, err := globalFilter(gen.AdminAppConfigAllowListItemFilter{ScopeType: &f}); err == nil {
			t.Fatalf("filter %+v was accepted", f)
		}
	}
	ok := gen.Domain
	if _, err := globalFilter(gen.AdminAppConfigAllowListItemFilter{ScopeType: &gen.AppConfigScopeTypeEnumFilter{Equals: &ok}}); err != nil {
		t.Fatal(err)
	}
}
