package sessionstore

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// ownedGrants gives the bits it names on the entities and, as governed, on the scopes.
type ownedGrants struct {
	owned    map[entity.RuntimeID]rbac.Permission
	governed map[entity.RuntimeID]rbac.Permission
}

func (g ownedGrants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = g.owned[id]
	}
	return out, nil
}

func (g ownedGrants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes))
	for _, sc := range q.Scopes {
		out[sc] = g.governed[sc]
	}
	return out, nil
}

// recordedAudit keeps the entries it is given.
type recordedAudit struct{ entries []audit.Entry }

func (r *recordedAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	r.entries = append(r.entries, e)
	return nil
}

// A create that names a virtual folder the user may not read is refused before the write, and
// the audit entry records a refusal, not a failure.
func TestCreateRefusesAReferenceTheUserCannotRead(t *testing.T) {
	pool := dbtest.New(t)
	project := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	user := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())), Role: rbac.User}
	global := entity.RuntimeID{Type: rbacstore.GlobalType, UUID: uuid.Must(uuid.NewV7())}
	grants := ownedGrants{governed: map[entity.RuntimeID]rbac.Permission{project.Runtime(): rbac.PermissionCreate}}
	rec := &recordedAudit{}
	s, err := New(Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grants, rbacstore.Singletons{Global: global}), Audit: rec, Positions: writepos.New()},
		Graph:    &graph.Writer{},
		History:  &history.Writer{},
		Wakeup:   noWake{},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.7"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(user, user))
	folder := entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))
	_, err = s.Create(ctx, session.CreateInput{
		ProjectID:   project,
		KernelGroup: session.KernelGroupInput{Mounts: []session.MountInput{{VFolderID: folder}}},
	})
	if !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create = %v, want forbidden", err)
	}
	if len(rec.entries) != 1 || rec.entries[0].Result != audit.Refused {
		t.Errorf("audit = %+v, want one refusal", rec.entries)
	}
}
