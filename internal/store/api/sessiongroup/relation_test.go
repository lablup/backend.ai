package sessiongroupstore

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/sessiongroup"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func statement(t *testing.T, f sessiongroup.Filter) string {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.SessionGroups, Entity: sessiongroup.Type(), ID: schema.SessionGroupsID, CreatedAt: schema.SessionGroupsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{Where: filterCond(f), Columns: []schema.AnyCol{schema.SessionGroupsID}})
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(st.SQL, `"`, "")
}

// The sessions of a group are the sessions whose group is the row, and exists false matches the
// groups with none.
func TestSessionsFilterReadsTheSessionsOfTheGroup(t *testing.T) {
	state := "running"
	sql := statement(t, sessiongroup.Filter{Sessions: &query.Relation[sessiongroup.SessionFilter]{
		Some: &sessiongroup.SessionFilter{State: &query.EnumFilter[string]{Equals: &state}},
	}})
	want := "FROM sessions AS r1 WHERE r1.session_group_id = session_groups.id AND r1.state = $1"
	if !strings.Contains(sql, want) {
		t.Errorf("sql = %s\nwant it to contain %s", sql, want)
	}
	sql = statement(t, sessiongroup.Filter{Sessions: &query.Relation[sessiongroup.SessionFilter]{Exists: new(false)}})
	want = "NOT (EXISTS (SELECT 1 FROM sessions AS r1 WHERE r1.session_group_id = session_groups.id))"
	if !strings.Contains(sql, want) {
		t.Errorf("sql = %s\nwant it to contain %s", sql, want)
	}
}
