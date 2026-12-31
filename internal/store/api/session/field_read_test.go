package sessionstore

import (
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// A kernel and a kernel group are read under the READ of their session: the ids of another
// user's session and the ids that do not exist are the same failure, and a superadmin reads
// every row it names.
func TestBulkGetKernelsAndGroupsAreGatedByTheSession(t *testing.T) {
	pool := dbtest.New(t)
	mine, theirs := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	var kernels, groups [2]uuid.UUID
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	for i, id := range []uuid.UUID{mine, theirs} {
		groups[i], kernels[i] = uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		for _, st := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO sessions (id, name, session_type, tier, cluster_size, resource_group_id, project_id, state, agent_selection_policy, handler_options, desired_state, state_changed_at, updated_at)
				VALUES ($1, gen_random_uuid()::text, 'interactive', 0, 1, $2, $2, 'pending', 'strict', '{}', 'running', now(), now())`, []any{id, uuid.Must(uuid.NewV7())}},
			{`INSERT INTO kernel_groups (id, session_id, role, replica_count) VALUES ($1, $2, 'main', 1)`, []any{groups[i], id}},
			{`INSERT INTO kernels (id, session_id, kernel_group_id, cluster_idx, local_rank, cluster_hostname, state, state_changed_at, updated_at)
				VALUES ($1, $2, $3, 1, 0, 'main1', 'pending', now(), now())`, []any{kernels[i], id, groups[i]}},
		} {
			if _, err := tx.Exec(t.Context(), st.sql, st.args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	user := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
	global := entity.RuntimeID{Type: rbacstore.GlobalType, UUID: uuid.Must(uuid.NewV7())}
	grants := ownedGrants{owned: map[entity.RuntimeID]rbac.Permission{entity.NewID[entity.SessionKind](mine).Runtime(): rbac.PermissionRead}}
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grants, rbacstore.Singletons{Global: global}), Audit: audit.Recorder(noAudit{}), Positions: writepos.New()},
		Graph:    &graph.Writer{},
		History:  &history.Writer{},
		Wakeup:   noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.7"))
	asUser := requestctx.WithActor(ctx, requestctx.UserActor(user, user))
	admin := requestctx.ActorUser{ID: user.ID, Role: rbac.Superadmin}
	asAdmin := requestctx.WithActor(ctx, requestctx.UserActor(admin, admin))

	kid := func(i int) entity.KernelID { return entity.NewFieldID[entity.KernelKind](kernels[i]) }
	gid := func(i int) entity.KernelGroupID { return entity.NewFieldID[entity.KernelGroupKind](groups[i]) }
	missingKernel := entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7()))

	res, err := s.BulkGetKernels(asUser, []entity.KernelID{kid(0), kid(1), missingKernel})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Successes) != 1 || res.Successes[0].ID != kid(0) || res.Successes[0].SessionID.UUID() != mine {
		t.Errorf("kernels read = %+v, want the kernel of the user's own session only", res.Successes)
	}
	if len(res.Failed) != 2 || res.Failed[0].Err.Error() != res.Failed[1].Err.Error() {
		t.Errorf("failed = %+v, want the same failure for another user's kernel and a missing one", res.Failed)
	}
	groupRes, err := s.BulkGetKernelGroups(asUser, []entity.KernelGroupID{gid(0), gid(1)})
	if err != nil {
		t.Fatal(err)
	}
	if len(groupRes.Successes) != 1 || groupRes.Successes[0].ID != gid(0) || len(groupRes.Failed) != 1 {
		t.Errorf("kernel groups read = %+v, failed %+v", groupRes.Successes, groupRes.Failed)
	}
	all, err := s.BulkGetKernels(asAdmin, []entity.KernelID{kid(0), kid(1), missingKernel})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Successes) != 2 || len(all.Failed) != 1 || !errors.Is(all.Failed[0].Err, errcode.NotFound) {
		t.Errorf("superadmin read = %+v, failed %+v, want two kernels and the miss", all.Successes, all.Failed)
	}
}
