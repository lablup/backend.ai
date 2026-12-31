package rbacstore

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// ScopeQuery names the scopes a user may govern entities of a type in.
type ScopeQuery struct {
	Type   entity.Type
	Scopes []entity.RuntimeID
}

// PermissionReader reads the permission bits a user holds, in the transaction of
// the operation. It runs the own check and the govern check SQL.
type PermissionReader interface {
	// Owned returns, for each entity the user reaches through own, the bits it holds.
	Owned(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error)
	// Governed returns, for each scope the user reaches through govern, the bits it
	// holds on entities of the type within it.
	Governed(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, q ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error)
}

// Gate decides whether the acting user of the actor of a context (requestctx.ActingUser)
// may run an operation. It has one
// method per operation shape; an entity store method calls it first, in its transaction.
//
// A superadmin passes every shape, as the validators of the Python manager do. A monitor
// passes every shape that reads the permission graph (Single, Bulk, Unrestricted, Scope, ScopeEach, Membership,
// Relation and Global) when the permission is READ, as a superadmin does, and is decided
// like any other role for any other permission. Any other role is
// decided by the bits the PermissionReader reads:
//
//	Single, Bulk, Relation  own: the entity (each end of a relation) holds the bit
//	Scope                   govern: each named scope holds the bit for the entity type
//	ScopeEach               govern: as Scope, each scope on its own; a refusal is Denied, not an error
//	Membership              govern: the project holds the bit for the user entity type
//	Global                  govern on the global singleton; a monitor passes a read
//	Superadmin              the role superadmin, no bits; no other role passes
//	MonitorRead             the role superadmin or monitor, no bits, a READ only
//
// An operation on the public singleton is a Scope decision on PublicID.
//
// A refusal is errcode Forbidden, and a context without an acting user is errcode Unauthorized.
type Gate struct {
	reader     PermissionReader
	singletons Singletons
}

// NewGate returns a Gate that reads permissions through r. s holds the ids of the global
// singletons (LoadSingletons).
func NewGate(r PermissionReader, s Singletons) *Gate {
	return &Gate{reader: r, singletons: s}
}

// GlobalID returns the id of the global singleton, the scope every entity is created in.
func (g *Gate) GlobalID() entity.RuntimeID { return g.singletons.Global }

// PublicID returns the id of the public singleton, the scope of a public operation.
func (g *Gate) PublicID() entity.RuntimeID { return g.singletons.Public }

// Single decides an operation on one entity.
func (g *Gate) Single(ctx context.Context, tx pgx.Tx, op rbac.SingleOp, id entity.RuntimeID) error {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return err
	}
	if !admits(p, op.Operation, id) {
		return forbidden(op.Operation)
	}
	if passesAll(p, op.Operation) {
		return nil
	}
	owned, err := g.reader.Owned(ctx, tx, p, []entity.RuntimeID{id})
	if err != nil {
		return err
	}
	return refuseUnless(op.Operation, owned[id].Covers(op.Permission))
}

// Bulk decides an operation on each of the entities. A refusal is not an error: the
// entities are split into Allowed and Denied, each in input order. A repeated id keeps
// every position and gets the same decision. A context without an acting user is an error.
func (g *Gate) Bulk(ctx context.Context, tx pgx.Tx, op rbac.BulkOp, ids []entity.RuntimeID) (rbac.BulkDecision, error) {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return rbac.BulkDecision{}, err
	}
	allowed := make(map[entity.RuntimeID]struct{}, len(ids))
	if passesAll(p, op.Operation) {
		for _, id := range ids {
			if admits(p, op.Operation, id) {
				allowed[id] = struct{}{}
			}
		}
		return partition(ids, allowed), nil
	}
	owned, err := g.reader.Owned(ctx, tx, p, ids)
	if err != nil {
		return rbac.BulkDecision{}, err
	}
	for _, id := range ids {
		if admits(p, op.Operation, id) && owned[id].Covers(op.Permission) {
			allowed[id] = struct{}{}
		}
	}
	return partition(ids, allowed), nil
}

// Unrestricted reports whether the acting user passes every Bulk decision of op without a read
// of the permission graph: a superadmin does, and a monitor does for a READ that is not
// SelfOnly. A read that filters rows by the permission of their ends uses it to skip the filter.
func (g *Gate) Unrestricted(ctx context.Context, op rbac.Operation) (bool, error) {
	p, err := g.actingUser(ctx, op)
	if err != nil {
		return false, err
	}
	return passesAll(p, op) && (!op.SelfOnly || p.Role == rbac.Superadmin), nil
}

// admits reports whether op can pass on id at all: a SelfOnly operation admits the acting user
// itself and a superadmin only.
func admits(p requestctx.ActorUser, op rbac.Operation, id entity.RuntimeID) bool {
	return !op.SelfOnly || p.Role == rbac.Superadmin || id == p.ID.Runtime()
}

// passesAll reports whether the user passes op on every entity without the permission
// graph: a superadmin always, a monitor for a READ.
func passesAll(p requestctx.ActorUser, op rbac.Operation) bool {
	return p.Role == rbac.Superadmin || (p.Role == rbac.Monitor && op.Permission == rbac.PermissionRead)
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

// Scope decides an operation within the scopes. One refused scope refuses all. A
// superadmin passes, and a monitor passes a read.
func (g *Gate) Scope(ctx context.Context, tx pgx.Tx, op rbac.ScopeOp, scopes []entity.RuntimeID) error {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return err
	}
	if passesAll(p, op.Operation) {
		return nil
	}
	return g.governs(ctx, tx, p, governCheck{op: op.Operation, scopes: scopes})
}

// ScopeEach decides an operation within each of the scopes on its own. A refusal is not an
// error: the scopes are split into Allowed and Denied, each in input order. A repeated scope
// keeps every position and gets the same decision. A superadmin passes every scope, and a
// monitor passes a read.
func (g *Gate) ScopeEach(ctx context.Context, tx pgx.Tx, op rbac.ScopeOp, scopes []entity.RuntimeID) (rbac.BulkDecision, error) {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return rbac.BulkDecision{}, err
	}
	if passesAll(p, op.Operation) {
		return rbac.BulkDecision{Allowed: slices.Clone(scopes)}, nil
	}
	governed, err := g.reader.Governed(ctx, tx, p, ScopeQuery{Type: op.EntityType, Scopes: scopes})
	if err != nil {
		return rbac.BulkDecision{}, err
	}
	allowed := make(map[entity.RuntimeID]struct{}, len(scopes))
	for _, scope := range scopes {
		if governed[scope].Covers(op.Permission) {
			allowed[scope] = struct{}{}
		}
	}
	return partition(scopes, allowed), nil
}

// Membership decides putting users on a project or taking them off: the project holds the
// bit for the entity type of op, as Scope decides.
func (g *Gate) Membership(ctx context.Context, tx pgx.Tx, op rbac.MembershipOp, project entity.ProjectID) error {
	return g.Scope(ctx, tx, rbac.ScopeOp(op), []entity.RuntimeID{project.Runtime()})
}

// Relation decides an operation that relates entities: every end must hold the bit, and
// one refused end refuses all. A superadmin passes, and a monitor passes a read.
func (g *Gate) Relation(ctx context.Context, tx pgx.Tx, op rbac.RelationOp, ends []entity.RuntimeID) error {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return err
	}
	if passesAll(p, op.Operation) {
		return nil
	}
	owned, err := g.reader.Owned(ctx, tx, p, ends)
	if err != nil {
		return err
	}
	for _, end := range ends {
		if !owned[end].Covers(op.Permission) {
			return forbidden(op.Operation)
		}
	}
	return nil
}

// Global decides an operation outside the permission graph: a superadmin passes, a
// monitor passes a read, and any other role needs the bit on the global singleton for
// the entity type.
func (g *Gate) Global(ctx context.Context, tx pgx.Tx, op rbac.GlobalOp) error {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return err
	}
	if passesAll(p, op.Operation) {
		return nil
	}
	return g.governs(ctx, tx, p, governCheck{op: op.Operation, scopes: []entity.RuntimeID{g.singletons.Global}})
}

// Superadmin decides an operation only a superadmin may run. It does not read the permission
// graph, and no other role passes, a monitor included.
func (g *Gate) Superadmin(ctx context.Context, op rbac.SuperadminOp) error {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return err
	}
	return refuseUnless(op.Operation, p.Role == rbac.Superadmin)
}

// MonitorRead decides a READ only a superadmin and a monitor may run. It does not read the
// permission graph, and an operation of another permission is refused for every role.
func (g *Gate) MonitorRead(ctx context.Context, op rbac.MonitorReadOp) error {
	p, err := g.actingUser(ctx, op.Operation)
	if err != nil {
		return err
	}
	return refuseUnless(op.Operation, op.Permission == rbac.PermissionRead && passesAll(p, op.Operation))
}

// governCheck is an operation and the scopes it needs the bit in.
type governCheck struct {
	op     rbac.Operation
	scopes []entity.RuntimeID
}

// governs requires the bit of the operation on its entity type in each scope.
func (g *Gate) governs(ctx context.Context, tx pgx.Tx, p requestctx.ActorUser, c governCheck) error {
	governed, err := g.reader.Governed(ctx, tx, p, ScopeQuery{Type: c.op.EntityType, Scopes: c.scopes})
	if err != nil {
		return err
	}
	for _, scope := range c.scopes {
		if !governed[scope].Covers(c.op.Permission) {
			return forbidden(c.op)
		}
	}
	return nil
}

// actingUser returns the user the request of ctx runs as, or the Unauthorized error when
// there is none (no actor, the worker, or no role).
func (g *Gate) actingUser(ctx context.Context, op rbac.Operation) (requestctx.ActorUser, error) {
	u, ok := requestctx.ActingUser(ctx)
	if !ok {
		return requestctx.ActorUser{}, errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Unauthorized)
	}
	return u, nil
}

func forbidden(op rbac.Operation) error {
	return errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Forbidden)
}

func refuseUnless(op rbac.Operation, ok bool) error {
	if ok {
		return nil
	}
	return forbidden(op)
}
