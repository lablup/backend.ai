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
	"github.com/lablup/backend.ai/internal/store/api/permission/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Held answers, for each query, the operations the acting user holds on the entity type in the
// scope through the ready roles of the scope. A superadmin holds every operation of the matrix.
// Each answer is in the order of the queries.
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
		var mask int32
		if r.actor.Role == rbac.Superadmin {
			mask = allBits(q.EntityType)
		} else {
			got, err := r.s.q.HeldPermissionBits(ctx, tx, sqlgen.HeldPermissionBitsParams{
				ScopeType: string(q.ScopeType), ScopeID: q.ScopeID, UserID: r.actor.ID, EntityType: q.EntityType,
			})
			if err != nil {
				return nil, err
			}
			mask = got
		}
		for _, b := range permission.Bits() {
			if mask&int32(b) != 0 {
				out[i].Bits = append(out[i].Bits, b)
			}
		}
	}
	return out, nil
}

func allBits(entityType string) int32 {
	var mask int32
	for _, b := range permission.Bits() {
		if permission.Allowed(entityType, b) {
			mask |= int32(b)
		}
	}
	return mask
}
