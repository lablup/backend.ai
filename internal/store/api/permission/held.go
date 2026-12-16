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
	scopesOf := map[string][]entity.RuntimeID{}
	var types []string
	for _, q := range r.queries {
		if !permission.Known(q.EntityType) {
			continue
		}
		if _, ok := scopesOf[q.EntityType]; !ok {
			types = append(types, q.EntityType)
		}
		scopesOf[q.EntityType] = append(scopesOf[q.EntityType], entity.RuntimeID{Type: q.ScopeType, UUID: q.ScopeID})
	}
	granted := make(map[string]map[entity.RuntimeID]rbac.Permission, len(types))
	free := make(map[string]rbac.Permission, len(types))
	for _, typ := range types {
		var open rbac.Permission
		for _, b := range permission.Bits() {
			all, err := r.s.env.Gate.Unrestricted(ctx, rbac.Operation{EntityType: entity.Type(typ), Permission: b})
			if err != nil {
				return nil, err
			}
			if all {
				open |= b
			}
		}
		free[typ] = open
		if open == allOf(permission.Bits()) {
			continue
		}
		got, err := r.s.reader.Governed(ctx, tx, r.actor, rbacstore.ScopeQuery{Type: entity.Type(typ), Scopes: scopesOf[typ]})
		if err != nil {
			return nil, err
		}
		granted[typ] = got
	}
	out := make([]permission.Held, len(r.queries))
	for i, q := range r.queries {
		out[i] = permission.Held{HeldQuery: q}
		mask := free[q.EntityType] | granted[q.EntityType][entity.RuntimeID{Type: q.ScopeType, UUID: q.ScopeID}]
		for _, b := range permission.Bits() {
			if mask&b != 0 && permission.Allowed(q.EntityType, b) {
				out[i].Bits = append(out[i].Bits, b)
			}
		}
	}
	return out, nil
}

func allOf(bits []rbac.Permission) rbac.Permission {
	var m rbac.Permission
	for _, b := range bits {
		m |= b
	}
	return m
}
