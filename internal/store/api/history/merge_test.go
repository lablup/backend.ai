package historystore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	"github.com/lablup/backend.ai/internal/store/api/search"
)

func TestMergedCursorsAreOrderedByPositionNotByString(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	older := search.Cursor{CreatedAt: now.Add(-time.Hour), ID: uuid.MustParse("ffffffff-0000-7000-8000-000000000000")}
	sameTimeLow := search.Cursor{CreatedAt: now, ID: uuid.MustParse("00000000-0000-7000-8000-000000000001")}
	sameTimeHigh := search.Cursor{CreatedAt: now, ID: uuid.MustParse("00000000-0000-7000-8000-000000000002")}
	newest := search.Cursor{CreatedAt: now.Add(time.Hour), ID: uuid.MustParse("00000000-0000-7000-8000-000000000000")}

	got := historystore.MergeCursors([]search.Cursor{older, sameTimeLow, newest, sameTimeHigh})
	require.Equal(t, []search.Cursor{newest, sameTimeHigh, sameTimeLow, older}, got)
}

func TestACategoryConditionPicksTheTables(t *testing.T) {
	observed, state := history.CategoryObservedState, history.CategoryState
	cases := []struct {
		name      string
		filter    history.Filter
		main, obs bool
	}{
		{"none", history.Filter{}, true, true},
		{"observed only", history.Filter{Category: &query.EnumFilter[history.Category]{Equals: &observed}}, false, true},
		{"state only", history.Filter{Category: &query.EnumFilter[history.Category]{Equals: &state}}, true, false},
		{"in both", history.Filter{Category: &query.EnumFilter[history.Category]{In: []history.Category{observed, state}}}, true, true},
		{"not observed", history.Filter{Category: &query.EnumFilter[history.Category]{NotEquals: &observed}}, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			main, obs := historystore.Tables(c.filter)
			require.Equal(t, c.main, main)
			require.Equal(t, c.obs, obs)
		})
	}
}
