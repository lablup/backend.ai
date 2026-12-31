package sessionstore

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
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

// typedGrants governs one scope with the CREATE of the entity types of created alone, and
// gives the READ of every entity referred to.
type typedGrants struct {
	created map[entity.Type]bool
}

func (g typedGrants) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = rbac.PermissionRead
	}
	return out, nil
}

func (g typedGrants) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes))
	for _, scope := range q.Scopes {
		if g.created[q.Type] {
			out[scope] = rbac.PermissionCreate
		}
	}
	return out, nil
}

// A create that names a port needs the CREATE of an ingress in the project too; one that names
// a group alone does not.
func TestCreateNeedsTheIngressCreateToOpenAnIngress(t *testing.T) {
	pool := dbtest.New(t)
	w := sessionstoretest.New(t, pool)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	project := entity.NewID[entity.ProjectKind](w.Project)
	user := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](w.User), Role: rbac.User}
	ctx := requestctx.WithClientIP(requestctx.WithRequestID(t.Context(), "request-1"), netip.MustParseAddr("192.0.2.7"))
	ctx = requestctx.WithActor(ctx, requestctx.UserActor(user, user))
	// The group is in no allow relation, so a create that passes the permission is refused on it.
	group := entity.NewID[ingressgatewaygroup.Kind](w.Image)
	port := 443
	for _, c := range []struct {
		name    string
		port    *int
		created []entity.Type
		want    errcode.Kind
	}{
		{"no session create", nil, []entity.Type{ingress.Kind{}.Type()}, errcode.Forbidden},
		{"a port with no ingress create", &port, []entity.Type{session.Type()}, errcode.Forbidden},
		{"a group alone with no ingress create", nil, []entity.Type{session.Type()}, errcode.InvalidInput},
		{"a port with both", &port, []entity.Type{session.Type(), ingress.Kind{}.Type()}, errcode.InvalidInput},
	} {
		t.Run(c.name, func(t *testing.T) {
			grants := typedGrants{created: make(map[entity.Type]bool)}
			for _, typ := range c.created {
				grants.created[typ] = true
			}
			s, err := New(Deps{
				Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grants, singletons), Audit: &recordedAudit{}, Positions: writepos.New()},
				Graph:    graph.New(),
				History:  history.New(),
				Wakeup:   noWake{},
			})
			if err != nil {
				t.Fatal(err)
			}
			image := entity.NewID[entity.ImageKind](w.Image)
			_, err = s.Create(ctx, session.CreateInput{
				ProjectID:        project,
				ResourceGroupID:  new(entity.NewID[entity.ResourceGroupKind](w.Group)),
				KernelGroup:      session.KernelGroupInput{ImageID: &image, Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "1"}}},
				IngressFrontends: []session.AppFrontendInput{{AppName: "ttyd", GroupID: group, Port: c.port}},
			})
			if kind, _ := errcode.KindOf(err); kind != c.want {
				t.Errorf("create = %v, want %s", errors.Unwrap(err), c.want)
			}
		})
	}
}
