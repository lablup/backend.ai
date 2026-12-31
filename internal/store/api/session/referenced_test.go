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
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/session/sessionstoretest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// declaredGrants gives, on each entity, the bits the given operations ask of its type and
// nothing else.
type declaredGrants struct {
	ownedGrants
	ops []rbac.SingleOp
}

func (g declaredGrants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		for _, op := range g.ops {
			if op.EntityType == id.Type {
				out[id] |= op.Permission
			}
		}
	}
	return out, nil
}

// A create that refers to nothing optional asks on the entities it refers to exactly what
// AlwaysReferenced declares: it passes with those bits alone, and is refused without any one of
// them. This holds for an image the request names and for one a session profile fills in.
func TestCreateAsksTheAlwaysReferencedReads(t *testing.T) {
	pool := dbtest.New(t)
	w := sessionstoretest.New(t, pool)
	var profile uuid.UUID
	w.Scan(t, &profile, `INSERT INTO session_profiles (name, kernel_image_id) VALUES ('sp-'||gen_random_uuid()::text, @p1) RETURNING id`, pgx.NamedArgs{"p1": w.Image})
	w.Exec(t, `UPDATE resource_groups SET session_profile_id = @p1 WHERE id = @p2`, pgx.NamedArgs{"p1": profile, "p2": w.Group})
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	project := entity.NewID[entity.ProjectKind](w.Project)
	user := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](w.User), Role: rbac.User}
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.7"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(user, user))

	create := func(t *testing.T, image *entity.ImageID, ops []rbac.SingleOp) error {
		t.Helper()
		grants := declaredGrants{ownedGrants: ownedGrants{governed: map[entity.RuntimeID]rbac.Permission{project.Runtime(): rbac.PermissionCreate}}, ops: ops}
		s, err := New(Deps{
			Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grants, singletons), Audit: &recordedAudit{}, Positions: writepos.New()},
			Graph:    graph.New(),
			History:  history.New(),
			Wakeup:   noWake{},
		})
		if err != nil {
			t.Fatal(err)
		}
		_, err = s.Create(ctx, session.CreateInput{
			ProjectID:   project,
			KernelGroup: session.KernelGroupInput{ImageID: image, Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "1"}}},
		})
		return err
	}
	declared := createWrite{}.AlwaysReferenced()
	named := entity.NewID[entity.ImageKind](w.Image)
	for name, image := range map[string]*entity.ImageID{"named in the request": &named, "filled by a profile": nil} {
		t.Run(name, func(t *testing.T) {
			if err := create(t, image, declared); err != nil {
				t.Fatalf("create with the declared bits = %v", err)
			}
			for i, op := range declared {
				others := append(append([]rbac.SingleOp{}, declared[:i]...), declared[i+1:]...)
				if err := create(t, image, others); !errors.Is(err, errcode.Forbidden) {
					t.Errorf("create without the %s bit on %s = %v, want forbidden", op.ActionName, op.EntityType, err)
				}
			}
		})
	}
}
