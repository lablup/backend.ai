package rbacstore

import (
	"context"
	"errors"
	"fmt"
	"slices"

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

// TxBeginner starts the transaction of a decision that has none of its own. A
// *pgxpool.Pool is one.
type TxBeginner interface {
	BeginTx(ctx context.Context, opts pgx.TxOptions) (pgx.Tx, error)
}

// Gate decides whether the principal of a context may run an operation. It has one
// method per operation shape; an entity store method calls it first, in its transaction.
//
// A superadmin passes every shape, as the validators of the Python manager do. Any other
// role is decided by the bits the PermissionReader reads:
//
//	Single, Bulk, Relation  own: the entity (each end of a pair) holds the bit
//	Scope                   govern: each named scope holds the bit for the entity type
//	Global                  govern on the global singleton; a monitor passes a read
//	Public                  every authenticated user
//
// A refusal is errcode Forbidden, and a context without a principal is errcode Unauthorized.
type Gate struct {
	reader   PermissionReader
	globalID entity.RuntimeID
	db       TxBeginner
}

// NewGate returns a Gate that reads permissions through r. globalID is the id of the
// global singleton (LoadGlobalID). Global has no transaction, so it reads in one that
// db begins.
func NewGate(r PermissionReader, globalID entity.RuntimeID, db TxBeginner) *Gate {
	return &Gate{reader: r, globalID: globalID, db: db}
}

// Single decides an operation on one entity.
func (g *Gate) Single(ctx context.Context, tx pgx.Tx, op rbac.SingleOp, id entity.RuntimeID) error {
	p, err := g.principal(ctx, op.Operation)
	if err != nil {
		return err
	}
	if p.Role == rbac.Superadmin {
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
// every position and gets the same decision. A context without a principal is an error.
func (g *Gate) Bulk(ctx context.Context, tx pgx.Tx, op rbac.BulkOp, ids []entity.RuntimeID) (rbac.BulkDecision, error) {
	p, err := g.principal(ctx, op.Operation)
	if err != nil {
		return rbac.BulkDecision{}, err
	}
	if p.Role == rbac.Superadmin {
		return rbac.BulkDecision{Allowed: slices.Clone(ids)}, nil
	}
	owned, err := g.reader.Owned(ctx, tx, p, ids)
	if err != nil {
		return rbac.BulkDecision{}, err
	}
	allowed := make(map[entity.RuntimeID]struct{}, len(ids))
	for _, id := range ids {
		if owned[id].Covers(op.Permission) {
			allowed[id] = struct{}{}
		}
	}
	return partition(ids, allowed), nil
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
func (g *Gate) Scope(ctx context.Context, tx pgx.Tx, op rbac.ScopeOp, scopes []entity.RuntimeID) error {
	p, err := g.principal(ctx, op.Operation)
	if err != nil {
		return err
	}
	if p.Role == rbac.Superadmin {
		return nil
	}
	return g.governs(ctx, tx, p, governCheck{op: op.Operation, scopes: scopes})
}

// Relation decides an operation that relates two entities: both ends must hold the bit.
func (g *Gate) Relation(ctx context.Context, tx pgx.Tx, op rbac.RelationOp, pair Pair) error {
	p, err := g.principal(ctx, op.Operation)
	if err != nil {
		return err
	}
	if p.Role == rbac.Superadmin {
		return nil
	}
	ends := []entity.RuntimeID{pair.From, pair.To}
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
func (g *Gate) Global(ctx context.Context, op rbac.GlobalOp) error {
	p, err := g.principal(ctx, op.Operation)
	if err != nil {
		return err
	}
	if p.Role == rbac.Superadmin {
		return nil
	}
	if p.Role == rbac.Monitor && op.Permission == rbac.PermissionRead {
		return nil
	}
	if g.db == nil {
		return errors.New("the gate has no transaction source for a global decision")
	}
	tx, err := g.db.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return fmt.Errorf("begin the global decision: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	return g.governs(ctx, tx, p, governCheck{op: op.Operation, scopes: []entity.RuntimeID{g.globalID}})
}

// Public decides an operation open to every authenticated user.
func (g *Gate) Public(ctx context.Context, op rbac.PublicOp) error {
	_, err := g.principal(ctx, op.Operation)
	return err
}

// governCheck is an operation and the scopes it needs the bit in.
type governCheck struct {
	op     rbac.Operation
	scopes []entity.RuntimeID
}

// governs requires the bit of the operation on its entity type in each scope.
func (g *Gate) governs(ctx context.Context, tx pgx.Tx, p rbac.Principal, c governCheck) error {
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

// principal returns the principal of ctx, or the Unauthorized error when there is none.
func (g *Gate) principal(ctx context.Context, op rbac.Operation) (rbac.Principal, error) {
	p, ok := rbac.PrincipalFrom(ctx)
	if !ok || p.Role == rbac.RoleUnknown {
		return rbac.Principal{}, errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Unauthorized)
	}
	return p, nil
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
