package sessionstore

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

func kernelGroupStatement(t *testing.T, f session.Filter) string {
	t.Helper()
	spec, err := search.NewSpec(search.SpecOptions{
		Table: schema.Sessions, Entity: session.Type(), ID: schema.SessionsID, CreatedAt: schema.SessionsCreatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := spec.Statement(search.Query{Where: (&Store{}).filterCond(f), Columns: []schema.AnyCol{schema.SessionsID}})
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(st.SQL, `"`, "")
}

// The environment variables of the kernel groups of a session are two steps away: the kernel
// groups of the session, then their variables.
func TestKernelGroupEnvironFilterReadsTheVariablesOfTheKernelGroups(t *testing.T) {
	key := "PATH"
	sql := kernelGroupStatement(t, session.Filter{KernelGroupEnviron: &query.Relation[session.KernelGroupEnvironFilter]{
		Some: &session.KernelGroupEnvironFilter{Key: &query.StringFilter{Equals: &key}},
	}})
	want := "FROM kernel_groups AS r1 WHERE r1.session_id = sessions.id AND EXISTS (SELECT 1 FROM kernel_group_environ AS r2 WHERE r2.kernel_group_id = r1.id AND (r2.key = $1))"
	if !strings.Contains(sql, want) {
		t.Errorf("sql = %s\nwant it to contain %s", sql, want)
	}
}

// The slot name of a resource slot is the name of the slot type the row refers to.
func TestKernelGroupResourceSlotFilterReadsTheSlotTypeName(t *testing.T) {
	name := "cpu"
	sql := kernelGroupStatement(t, session.Filter{KernelGroupResourceSlots: &query.Relation[session.KernelGroupResourceSlotFilter]{
		None: &session.KernelGroupResourceSlotFilter{SlotName: &query.StringFilter{Equals: &name}},
	}})
	for _, want := range []string{
		"NOT (EXISTS (SELECT 1 FROM kernel_groups AS r1 WHERE r1.session_id = sessions.id",
		"FROM kernel_group_resource_slots AS r2 WHERE r2.kernel_group_id = r1.id",
		"FROM resource_slot_types AS r3 WHERE r3.id = r2.resource_slot_type_id AND (r3.slot_name = $1)",
	} {
		if !strings.Contains(sql, want) {
			t.Errorf("sql = %s\nwant it to contain %s", sql, want)
		}
	}
}

// A session is found by the environment variables and the resource slots of its kernel groups,
// and exists false finds the sessions with none.
func TestSearchByTheKernelGroupsOfASession(t *testing.T) {
	pool := dbtest.New(t)
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: &db.Pools{}, Gate: &rbacstore.Gate{}, Audit: audit.Recorder(noAudit{}), Positions: &writepos.Recorder{}},
		Graph:    &graph.Writer{},
		History:  &history.Writer{},
		Wakeup:   noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	err = dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		ctx := t.Context()
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Fatal(err)
		}
		project := uuid.Must(uuid.NewV7())
		var cpu uuid.UUID
		for _, slot := range []string{"cpu-kg", "mem-kg"} {
			var id uuid.UUID
			if err := tx.QueryRow(ctx, `INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') RETURNING id`, slot).Scan(&id); err != nil {
				t.Fatal(err)
			}
			if slot == "cpu-kg" {
				cpu = id
			}
		}
		withEnv, withSlot, bare := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		for _, id := range []uuid.UUID{withEnv, withSlot, bare} {
			if _, err := tx.Exec(ctx, `INSERT INTO sessions (id, name, session_type, tier, priority, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				VALUES ($1, gen_random_uuid()::text, 'interactive', 0, 0, 1, $2, $2, 'pending', 'strict', '{}', 'running', now(), now())`, id, project); err != nil {
				t.Fatal(err)
			}
		}
		envGroup, slotGroup := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		for _, g := range []struct{ id, session uuid.UUID }{{envGroup, withEnv}, {slotGroup, withSlot}} {
			if _, err := tx.Exec(ctx, `INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, g.id, g.session); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO kernel_group_environ (kernel_group_id, key, value) VALUES ($1, 'LANG', 'C')`, envGroup); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO kernel_group_resource_slots (kernel_group_id, resource_slot_type_id, quantity) VALUES ($1, $2, 4)`, slotGroup, cpu); err != nil {
			t.Fatal(err)
		}
		ids := func(f session.Filter) map[uuid.UUID]bool {
			f.ProjectID = &query.UUIDFilter{Equals: &project}
			q, err := s.searchQuery(session.SearchInput{Filter: f})
			if err != nil {
				t.Fatal(err)
			}
			res, err := s.searcher.Global(ctx, tx, q)
			if err != nil {
				t.Fatal(err)
			}
			out := map[uuid.UUID]bool{}
			for _, it := range res.Items {
				out[it.ID.UUID()] = true
			}
			return out
		}
		lang, cpuName, memName := "LANG", "cpu-kg", "mem-kg"
		none := false
		cases := []struct {
			name string
			f    session.Filter
			want []uuid.UUID
		}{
			{"environ some", session.Filter{KernelGroupEnviron: &query.Relation[session.KernelGroupEnvironFilter]{
				Some: &session.KernelGroupEnvironFilter{Key: &query.StringFilter{Equals: &lang}}}}, []uuid.UUID{withEnv}},
			{"environ none", session.Filter{KernelGroupEnviron: &query.Relation[session.KernelGroupEnvironFilter]{
				None: &session.KernelGroupEnvironFilter{Key: &query.StringFilter{Equals: &lang}}}}, []uuid.UUID{withSlot, bare}},
			{"environ exists false", session.Filter{KernelGroupEnviron: &query.Relation[session.KernelGroupEnvironFilter]{Exists: &none}}, []uuid.UUID{withSlot, bare}},
			{"slot name some", session.Filter{KernelGroupResourceSlots: &query.Relation[session.KernelGroupResourceSlotFilter]{
				Some: &session.KernelGroupResourceSlotFilter{SlotName: &query.StringFilter{Equals: &cpuName}}}}, []uuid.UUID{withSlot}},
			{"slot name of another type", session.Filter{KernelGroupResourceSlots: &query.Relation[session.KernelGroupResourceSlotFilter]{
				Some: &session.KernelGroupResourceSlotFilter{SlotName: &query.StringFilter{Equals: &memName}}}}, nil},
			{"slot exists false", session.Filter{KernelGroupResourceSlots: &query.Relation[session.KernelGroupResourceSlotFilter]{Exists: &none}}, []uuid.UUID{withEnv, bare}},
		}
		for _, c := range cases {
			got := ids(c.f)
			if len(got) != len(c.want) {
				t.Errorf("%s = %d sessions, want %d", c.name, len(got), len(c.want))
				continue
			}
			for _, w := range c.want {
				if !got[w] {
					t.Errorf("%s misses %s", c.name, w)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
