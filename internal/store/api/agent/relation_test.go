package agentstore

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func relationStatement(t *testing.T, f agent.Filter) search.Statement {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Agents, Entity: agent.Type(), ID: schema.AgentsID, CreatedAt: schema.AgentsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{Where: filterCond(f), Columns: []schema.AnyCol{schema.AgentsID}})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func hasAll(t *testing.T, sql string, parts ...string) {
	t.Helper()
	sql = strings.ReplaceAll(sql, `"`, "")
	for _, p := range parts {
		if !strings.Contains(sql, p) {
			t.Errorf("sql = %s\nwant it to contain %q", sql, p)
		}
	}
}

// The kernels of an agent are its current kernels unless a condition names the state.
func TestKernelsFilterReadsTheCurrentKernels(t *testing.T) {
	running := "running"
	st := relationStatement(t, agent.Filter{Kernels: &query.Relation[agent.KernelFilter]{
		Some: &agent.KernelFilter{State: &query.EnumFilter[string]{Equals: &running}},
	}})
	hasAll(t, st.SQL, "FROM kernels AS r1 WHERE r1.agent_id = agents.id AND r1.state = $1")
	if strings.Contains(st.SQL, "is_current") {
		t.Errorf("sql = %s\nwant no is_current condition under a condition on the state", st.SQL)
	}
	st = relationStatement(t, agent.Filter{Kernels: &query.Relation[agent.KernelFilter]{Exists: new(false)}})
	hasAll(t, st.SQL, "NOT (EXISTS (SELECT 1 FROM kernels AS r1 WHERE r1.agent_id = agents.id AND r1.is_current = $1))")
}

// The sessions of an agent are the sessions of its current kernels: two steps.
func TestSessionsFilterReadsTheSessionsOfTheCurrentKernels(t *testing.T) {
	name := "x"
	st := relationStatement(t, agent.Filter{Sessions: &query.Relation[agent.SessionFilter]{
		Some: &agent.SessionFilter{Name: &query.StringFilter{Equals: &name}},
	}})
	hasAll(t, st.SQL, "FROM kernels AS r1 WHERE r1.agent_id = agents.id AND (r1.is_current = $1 AND EXISTS (SELECT 1 FROM sessions AS r2 WHERE r2.id = r1.session_id AND (r2.name = $2)))")
}
