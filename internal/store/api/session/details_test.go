package sessionstore

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/session/internal/sqlgen"
)

// seedSession inserts a pending session with one kernel group and one kernel whose allocation has
// no usage yet, and returns the kernel and the group.
func seedSession(t *testing.T, tx pgx.Tx, id uuid.UUID) (kernel, group uuid.UUID) {
	t.Helper()
	ctx := t.Context()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	group, kernel = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	slot := uuid.Must(uuid.NewV7())
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
			  VALUES ($1, 'details', 'interactive', 0, 1, $2, $2, 'pending', 'strict', '{}', 'running', now(), now())`, []any{id, uuid.Must(uuid.NewV7())}},
		{`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, []any{group, id}},
		{`INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
			  VALUES ($1, $2, $3, 1, 0, 'main1', 'pending', now(), now())`, []any{kernel, id, group}},
		{`INSERT INTO resource_slot_types (id, slot_name, slot_type) VALUES ($1, 'cpu', 'count')`, []any{slot}},
		{`INSERT INTO resource_allocations (kernel_id, requested, resource_slot_type_id) VALUES ($1, 2, $2)`, []any{kernel, slot}},
	}
	for _, s := range stmts {
		if _, err := tx.Exec(ctx, s.sql, s.args...); err != nil {
			t.Fatal(err)
		}
	}
	return kernel, group
}

// The detail of a session right after its create has allocations with no usage yet: Details
// reads them with an empty Used.
func TestDetailsReadsAllocationWithoutUsage(t *testing.T) {
	pool := dbtest.New(t)
	id := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		ctx := t.Context()
		seedSession(t, tx, id)
		r := detailsRead{s: &Store{q: sqlgen.New()}}
		got, err := r.Read(ctx, tx, []entity.SessionID{entity.NewID[entity.SessionKind](id)}, pipeline.Readable{All: true})
		if err != nil {
			t.Fatalf("Details read failed: %v", err)
		}
		if len(got) != 1 || len(got[0].Allocation) != 1 {
			t.Fatalf("details = %+v, want one allocation", got)
		}
		if a := got[0].Allocation[0]; a.SlotName != "cpu" || a.Requested != "2.000000" || a.Used != "" {
			t.Errorf("allocation = %+v, want cpu requested 2 and no usage", a)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The kernels of a session include the kernel a rerun ended; SelectKernels leaves it out unless
// the query has a condition on state.
func TestKernelsOfASessionIncludeTheEndedKernel(t *testing.T) {
	pool := dbtest.New(t)
	id := uuid.Must(uuid.NewV7())
	err := dbtest.InTx(t, pool, func(tx pgx.Tx) error {
		kernel, group := seedSession(t, tx, id)
		if _, err := tx.Exec(t.Context(), `INSERT INTO kernels (session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, is_current, state_changed_at, terminated_at, updated_at)
			VALUES ($1, $2, 1, 0, 'main1', 'terminated', false, now(), now(), now())`, id, group); err != nil {
			t.Fatal(err)
		}
		lists, err := (&Store{q: sqlgen.New()}).kernelLists(t.Context(), tx, []entity.SessionID{entity.NewID[entity.SessionKind](id)})
		if err != nil || len(lists) != 1 || len(lists[0].Kernels) != 2 {
			t.Fatalf("kernels = %+v, %v, want the current and the ended kernel", lists, err)
		}
		if got := session.SelectKernels(lists[0].Kernels, session.KernelQuery{}); len(got.Items) != 1 || got.Items[0].ID.UUID() != kernel {
			t.Errorf("without a state condition = %+v, want the current kernel", got.Items)
		}
		ended := &query.EnumFilter[string]{Equals: ptr("terminated")}
		if got := session.SelectKernels(lists[0].Kernels, session.KernelQuery{Filter: session.KernelFilter{State: ended}}); len(got.Items) != 1 || got.Items[0].IsCurrent {
			t.Errorf("with a state condition = %+v, want the ended kernel", got.Items)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func ptr[T any](v T) *T { return &v }
