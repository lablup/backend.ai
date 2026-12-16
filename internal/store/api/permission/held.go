package permissionstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Held answers, for each query, the operations the acting user holds on the entity type in the
// scope, by the same decision the gate makes: the ready roles of the scope and of the scopes
// above it. Each answer is in the order of the queries.
func (s *Store) Held(ctx context.Context, queries []permission.HeldQuery) ([]permission.Held, error) {
	actor, ok := requestctx.ActingUser(ctx)
	if !ok {
		return nil, errcode.NewEntity(role.Type(), errcode.Read, errcode.Unauthorized)
	}
	return pipeline.Read(ctx, s.env, heldRead{s: s, actor: actor, queries: queries})
}

// heldRead is the read of Store.Held.
type heldRead struct {
	s       *Store
	actor   requestctx.ActorUser
	queries []permission.HeldQuery
}

func (r heldRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: permission.HeldOperation(), Scopes: []entity.RuntimeID{r.actor.ID.Runtime()}}
}

func (heldRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r heldRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) ([]permission.Held, error) {
	out := make([]permission.Held, len(r.queries))
	for i, q := range r.queries {
		out[i] = permission.Held{HeldQuery: q}
		scope := entity.RuntimeID{Type: q.ScopeType, UUID: q.ScopeID}
		got, err := r.s.reader.Governed(ctx, tx, r.actor, rbacstore.ScopeQuery{Type: entity.Type(q.EntityType), Scopes: []entity.RuntimeID{scope}})
		if err != nil {
			return nil, err
		}
		mask := got[scope]
		for _, b := range permission.Bits() {
			if mask&b != 0 && permission.Allowed(q.EntityType, b) {
				out[i].Bits = append(out[i].Bits, b)
			}
		}
	}
	return out, nil
}
