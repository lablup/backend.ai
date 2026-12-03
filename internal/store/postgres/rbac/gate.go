package rbacstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ScopeQuery names the scopes a principal may govern entities of a type in.
type ScopeQuery struct {
	Type   entity.Type
	Scopes []entity.RuntimeID
}

// Pair is the two entities of a relation operation.
type Pair struct {
	From, To entity.RuntimeID
}

// PermissionReader reads the permission bits a principal holds, in the transaction of
// the operation. It runs the own check and the govern check SQL.
type PermissionReader interface {
	// Owned returns, for each entity the principal reaches through own, the bits it holds.
	Owned(ctx context.Context, tx pgx.Tx, p rbac.Principal, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error)
	// Governed returns, for each scope the principal reaches through govern, the bits it
	// holds on entities of the type within it.
	Governed(ctx context.Context, tx pgx.Tx, p rbac.Principal, q ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error)
}

// Gate decides whether the principal of a context may run an operation. It has one
// method per operation shape; an entity store method calls it first, in its transaction.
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
func (g *Gate) Single(ctx context.Context, _ pgx.Tx, op rbac.Operation, _ entity.RuntimeID) error {
	return g.require(ctx, op)
}

// Bulk decides an operation on each of the entities. A refusal is not an error: the
// entities are split into Allowed and Denied, each in input order. A repeated id keeps
// every position and gets the same decision. A context without a principal is an error.
func (g *Gate) Bulk(ctx context.Context, tx pgx.Tx, op rbac.Operation, ids []entity.RuntimeID) (rbac.BulkDecision, error) {
	allowed, err := g.allowedIDs(ctx, tx, op, ids)
	if err != nil {
		return rbac.BulkDecision{}, err
	}
	return partition(ids, allowed), nil
}

// allowedIDs returns the ids the principal may run the operation on. The own and govern
// bits read through the PermissionReader (Owned, Governed) join here.
func (g *Gate) allowedIDs(ctx context.Context, _ pgx.Tx, op rbac.Operation, ids []entity.RuntimeID) (map[entity.RuntimeID]struct{}, error) {
	ok, err := g.decide(ctx, op)
	if err != nil {
		return nil, err
	}
	allowed := make(map[entity.RuntimeID]struct{}, len(ids))
	if ok {
		for _, id := range ids {
			allowed[id] = struct{}{}
		}
	}
	return allowed, nil
}

// partition splits ids by the allowed set, keeping the input order.
func partition(ids []entity.RuntimeID, allowed map[entity.RuntimeID]struct{}) rbac.BulkDecision {
	var d rbac.BulkDecision
	for _, id := range ids {
		if _, ok := allowed[id]; ok {
			d.Allowed = append(d.Allowed, id)
		} else {
			d.Denied = append(d.Denied, id)
		}
	}
	return d
}

// Scope decides an operation within the scopes. One refused scope refuses all.
func (g *Gate) Scope(ctx context.Context, _ pgx.Tx, op rbac.Operation, _ []entity.RuntimeID) error {
	return g.require(ctx, op)
}

// Relation decides an operation that relates two entities.
func (g *Gate) Relation(ctx context.Context, _ pgx.Tx, op rbac.Operation, _ Pair) error {
	return g.require(ctx, op)
}

// Global decides an operation outside the permission graph.
func (g *Gate) Global(ctx context.Context, op rbac.Operation) error {
	return g.require(ctx, op)
}

// Public decides an operation open to every authenticated user.
func (g *Gate) Public(ctx context.Context, op rbac.Operation) error {
	return g.require(ctx, op)
}

// require turns a refusal into the Forbidden error.
func (g *Gate) require(ctx context.Context, op rbac.Operation) error {
	allowed, err := g.decide(ctx, op)
	if err != nil {
		return err
	}
	if !allowed {
		return errcode.NewEntity(op.EntityType, errOperation(op), errcode.Forbidden)
	}
	return nil
}

// decide answers whether the principal may run the operation. The error is for a
// context without a principal (Unauthorized).
func (g *Gate) decide(ctx context.Context, op rbac.Operation) (bool, error) {
	p, ok := rbac.PrincipalFrom(ctx)
	if !ok || p.Role == rbac.RoleUnknown {
		return false, errcode.NewEntity(op.EntityType, errOperation(op), errcode.Unauthorized)
	}
	return p.Role == rbac.Superadmin, nil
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
