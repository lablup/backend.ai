package permissionstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/permission"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/role"
	"github.com/lablup/backend.ai/internal/store/api/permission/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Held answers, for each query, the operations the acting user holds on the entity type in the
// scope, by the same decision the gate makes: the ready roles of the scope and of the scopes
// above it. Each answer is in the order of the queries. `scope_admin` is the exception: only
// a ready role owned by the scope itself gives it, so a superadmin, a monitor and the roles of
// an upper scope do not.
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
	var adminScopes []entity.RuntimeID
	for _, q := range r.queries {
		if !permission.Known(q.EntityType) {
			continue
		}
		if q.EntityType == permission.ScopeAdmin {
			adminScopes = append(adminScopes, entity.RuntimeID{Type: q.ScopeType, UUID: q.ScopeID})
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
	admin, err := r.scopeAdminBits(ctx, tx, adminScopes)
	if err != nil {
		return nil, err
	}
	out := make([]permission.Held, len(r.queries))
	for i, q := range r.queries {
		out[i] = permission.Held{HeldQuery: q}
		if q.EntityType == permission.ScopeAdmin {
			// Only the roles owned by the scope give it: a superadmin, a monitor and a role of an upper scope do not.
			for _, b := range permission.Bits() {
				if admin[entity.RuntimeID{Type: q.ScopeType, UUID: q.ScopeID}]&b != 0 && permission.Allowed(q.EntityType, b) {
					out[i].Bits = append(out[i].Bits, b)
				}
			}
			continue
		}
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

// scopeAdminBits reads the bits of `scope_admin` that the roles owned by each scope give the
// acting user.
func (r heldRead) scopeAdminBits(ctx context.Context, tx pgx.Tx, scopes []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(scopes))
	if len(scopes) == 0 {
		return out, nil
	}
	types := make([]string, len(scopes))
	ids := make([]uuid.UUID, len(scopes))
	for i, s := range scopes {
		types[i], ids[i] = string(s.Type), s.UUID
	}
	rows, err := r.s.q.SelectScopeAdminBits(ctx, tx, sqlgen.SelectScopeAdminBitsParams{ScopeTypes: types, ScopeIds: ids, UserID: r.actor.ID})
	if err != nil {
		return nil, db.TranslateError(err, role.Type(), errcode.Read)
	}
	for _, row := range rows {
		out[entity.RuntimeID{Type: entity.Type(row.ScopeType), UUID: row.ScopeID}] = rbac.Permission(row.Granted)
	}
	return out, nil
}
