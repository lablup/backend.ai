package appconfigallowlistitemsrest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/appconfigallowlistitems/gen"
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
