package rbacsvc

import (
	"context"
	"errors"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// PermissionReader reads the permission bits a principal holds. The store implements it
// with the own check and the govern check SQL.
type PermissionReader interface {
	// Owned returns, for each entity the principal reaches through own, the bits it holds.
	Owned(ctx context.Context, p rbac.Principal, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error)
	// Governed returns, for each scope the principal reaches through govern, the bits it
	// holds on entities of type t within it.
	Governed(ctx context.Context, p rbac.Principal, t entity.Type, scopes []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error)
}

// Gate decides whether the principal of a context may run an operation. It has one
// method per operation shape; a service method calls it first.
//
// Only a superadmin passes for now. The PermissionReader takes part when the own and
// govern decisions are added; a refusal is errcode Forbidden, and a context without a
// principal is errcode Unauthorized.
type Gate struct {
	reader PermissionReader
}

// NewGate returns a Gate that reads permissions through r.
func NewGate(r PermissionReader) *Gate { return &Gate{reader: r} }

// Single decides an operation on one entity.
func (g *Gate) Single(ctx context.Context, op rbac.Operation, _ entity.RuntimeID) error {
	return g.decide(ctx, op)
}

// Bulk decides an operation on each of the entities. A refusal is not an error: the
// entities are split into allowed and denied. A context without a principal is an error.
func (g *Gate) Bulk(ctx context.Context, op rbac.Operation, ids []entity.RuntimeID) (allowed, denied []entity.RuntimeID, err error) {
	if err := g.decide(ctx, op); err != nil {
		if errors.Is(err, errcode.Forbidden) {
			return nil, ids, nil
		}
		return nil, nil, err
	}
	return ids, nil, nil
}

// Scope decides an operation within the scopes. One refused scope refuses all.
func (g *Gate) Scope(ctx context.Context, op rbac.Operation, _ []entity.RuntimeID) error {
	return g.decide(ctx, op)
}

// Relation decides an operation that relates two entities.
func (g *Gate) Relation(ctx context.Context, op rbac.Operation, _, _ entity.RuntimeID) error {
	return g.decide(ctx, op)
}

// Global decides an operation outside the permission graph.
func (g *Gate) Global(ctx context.Context, op rbac.Operation) error {
	return g.decide(ctx, op)
}

// Public decides an operation open to every authenticated user.
func (g *Gate) Public(ctx context.Context, op rbac.Operation) error {
	return g.decide(ctx, op)
}

func (g *Gate) decide(ctx context.Context, op rbac.Operation) error {
	p, ok := rbac.PrincipalFrom(ctx)
	if !ok || p.Role == rbac.RoleUnknown {
		return errcode.NewEntity(op.EntityType, errOperation(op), errcode.Unauthorized)
	}
	if p.Role != rbac.Superadmin {
		return errcode.NewEntity(op.EntityType, errOperation(op), errcode.Forbidden)
	}
	return nil
}

// errOperation is the errcode operation of the permission bit the operation requires.
func errOperation(op rbac.Operation) errcode.Operation {
	switch {
	case op.Permission.Covers(rbac.PermissionHardDelete):
		return errcode.Purge
	case op.Permission.Covers(rbac.PermissionSoftDelete):
		return errcode.SoftDelete
	case op.Permission.Covers(rbac.PermissionCreate):
		return errcode.Create
	case op.Permission.Covers(rbac.PermissionUpdate):
		return errcode.Update
	default:
		return errcode.Read
	}
}
