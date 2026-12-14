package pipeline

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

// Write runs one write as one transaction: caller, guard, position, tx, audit, gate, body. The
// error of the gate or the body is returned after the commit, with its audit entry.
func Write[T any](ctx context.Context, env Env, w Writer[T]) (T, error) {
	var zero T
	req := w.Requirement()
	shape, err := shapeOf(req)
	if err != nil {
		return zero, err
	}
	c := &call{env: env, op: req.Operation(), kind: shape.kind, targets: shape.targets, scopes: shape.scopes}
	if d, ok := w.(AuditDetailer); ok {
		c.detail = d.AuditDetail()
	}
	body := &writeBody[T]{w: w}
	steps := chain{writeCaller{}, guard{err: validate(req)}, position{}, writeTx{}, auditStep{}, gateStep{req: req}, body}
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	if c.failed != nil {
		return zero, c.failed
	}
	return body.value, nil
}

// Read runs one read as one transaction on the pool of its read target: caller, guard, tx,
// gate, body. It records no audit entry and no write position.
func Read[T any](ctx context.Context, env Env, r Reader[T]) (T, error) {
	var zero T
	req := r.Requirement()
	c := &call{env: env, op: req.Operation()}
	body := &readBody[T]{r: r}
	steps := chain{readCaller{}, guard{err: validate(req)}, readTx{target: r.ReadTarget()}, gateStep{req: req}, body}
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	return body.value, nil
}

// WriteBulk runs a partial bulk write as one transaction. Gate.Bulk decides the targets of
// every item first; an item with a denied end is a failure with a Forbidden error and its
// body does not run. Each other item runs the audit and body steps in its own savepoint,
// so its failure undoes only its own writes. Every item gets an entry, and the entries
// share the action id. A failure of an item is not an error of the call. No item is an
// empty result with no entry; an item named twice is InvalidInput with no entry.
func WriteBulk[K comparable, T any](ctx context.Context, env Env, w BulkWriter[K, T]) (query.Partial[K, T], error) {
	req := w.Requirement()
	items := w.Items()
	c := &call{env: env, op: req.Op.Operation, kind: bulkActionKind(req.Kind)}
	body := &bulkWrite[K, T]{w: w, req: req}
	steps := chain{writeCaller{}, bulkGuard(req, items, targetCounts(w, items), false), position{}, writeTx{}, body}
	if err := steps.run(ctx, c); err != nil {
		return query.Partial[K, T]{}, err
	}
	return body.out, nil
}

// ReadBulk runs a partial bulk read as one transaction on the pool of its read target, like
// WriteBulk: a denied item is a failure, and each other item is read in its own savepoint.
// It records no audit entry. No item and an item named twice are InvalidInput.
func ReadBulk[K comparable, T any](ctx context.Context, env Env, r BulkReader[K, T]) (query.Partial[K, T], error) {
	req := r.Requirement()
	items := r.Items()
	c := &call{env: env, op: req.Op.Operation}
	body := &bulkRead[K, T]{r: r, req: req}
	steps := chain{readCaller{}, bulkGuard(req, items, targetCounts(r, items), true), readTx{target: r.ReadTarget()}, body}
	if err := steps.run(ctx, c); err != nil {
		return query.Partial[K, T]{}, err
	}
	return body.out, nil
}

// ReadNested runs a read of the rows under several parents as one transaction on the pool of
// its read target. Gate.Bulk decides every parent, and a denied parent is a failure with a
// Forbidden error. Gate.Bulk then decides every end of the rows under the allowed parents,
// and a row whose end is denied is not read, as if it did not exist. The body runs once for
// all the allowed parents. It records no audit entry. No parent is an empty result; a parent
// named twice is InvalidInput.
func ReadNested[I ID, T any](ctx context.Context, env Env, r NestedReader[I, T]) (query.Partial[I, T], error) {
	req := r.Requirement()
	parents := r.Parents()
	c := &call{env: env, op: req.Op.Operation}
	body := &nestedRead[I, T]{r: r, req: req}
	g := guard{empty: len(parents) == 0}
	if hasDuplicate(parents) {
		g.err = invalidInput(req.Op.Operation, "an entity is named twice")
	}
	steps := chain{readCaller{}, g, readTx{target: r.ReadTarget()}, body}
	if err := steps.run(ctx, c); err != nil {
		return query.Partial[I, T]{}, err
	}
	return body.out, nil
}

// ReadScopeEach runs a read of a list under each of several parents as one transaction on the
// pool of its read target. Gate.ScopeEach decides every parent as a scope, and the body runs
// once for the parents that passed, which it gets in Granted.Scopes. A parent that did not pass
// is not an error: its list is Empty. It returns one answer per parent, in request order, and
// records no audit entry. No parent is an empty result; a parent named twice is InvalidInput.
func ReadScopeEach[I ID, T any](ctx context.Context, env Env, r ScopeEachReader[I, T]) ([]T, error) {
	req := r.Requirement()
	parents := r.Parents()
	c := &call{env: env, op: req.Op.Operation}
	body := &scopeEachRead[I, T]{r: r, req: req}
	g := guard{empty: len(parents) == 0}
	if hasDuplicate(parents) {
		g.err = invalidInput(req.Op.Operation, "an entity is named twice")
	}
	steps := chain{readCaller{}, g, readTx{target: r.ReadTarget()}, body}
	if err := steps.run(ctx, c); err != nil {
		return nil, err
	}
	return body.out, nil
}

// targetsOf is the part of a bulk writer or reader that names the targets of an item.
type targetsOf[K comparable] interface {
	Targets(item K) []entity.RuntimeID
}

// targetCounts is the number of targets of each item.
func targetCounts[K comparable](e targetsOf[K], items []K) []int {
	counts := make([]int, len(items))
	for i, item := range items {
		counts[i] = len(e.Targets(item))
	}
	return counts
}

// bulkGuard rejects a list with an item named twice, and an item whose targets do not fit the
// kind: one entity, or the two targets of a relation, so no item runs without a decision. No
// item is an empty result of a write and InvalidInput of a read.
func bulkGuard[K comparable](req rbac.BulkRequirement, items []K, targets []int, read bool) guard {
	noun := "an entity"
	if req.Kind == rbac.BulkRelations {
		noun = "a relation"
	}
	switch {
	case len(items) == 0 && read:
		none := "no entity is named"
		if req.Kind == rbac.BulkRelations {
			none = "no relation is named"
		}
		return guard{err: invalidInput(req.Op.Operation, none)}
	case len(items) == 0:
		return guard{empty: true}
	case hasDuplicate(items):
		return guard{err: invalidInput(req.Op.Operation, noun+" is named twice")}
	}
	want := 1
	if req.Kind == rbac.BulkRelations {
		want = 2
	}
	for _, n := range targets {
		if n != want {
			return guard{err: invalidInput(req.Op.Operation, noun+" does not name its entities")}
		}
	}
	return guard{}
}

// bulkWrite decides every item and runs the audit and body steps of each allowed item.
type bulkWrite[K comparable, T any] struct {
	w   BulkWriter[K, T]
	req rbac.BulkRequirement
	out query.Partial[K, T]
}

func (s *bulkWrite[K, T]) around(ctx context.Context, c *call, _ chain) error {
	items := s.w.Items()
	targets := make([][]entity.RuntimeID, len(items))
	for i, item := range items {
		targets[i] = s.w.Targets(item)
	}
	denied, err := c.denied(ctx, s.req.Op, bulkKeys(s.req.Kind, targets))
	if err != nil {
		return err
	}
	for i, item := range items {
		shape := itemShape(s.req.Kind, targets[i])
		c.targets, c.scopes, c.failed = shape.targets, shape.scopes, nil
		body := &itemWrite[K, T]{w: s.w, item: item}
		if anyDenied(denied, targets[i]) {
			c.failed = forbidden(s.req.Op.Operation)
			o := outcome{result: audit.Refused, err: c.failed, started: time.Now()}
			if err := c.env.Audit.Record(ctx, c.tx, c.run.entry(o, c.targets, c.scopes)); err != nil {
				return err
			}
		} else if err := (chain{auditStep{}, body}).run(ctx, c); err != nil {
			return err
		}
		if c.failed != nil {
			s.out.Failed = append(s.out.Failed, query.Failure[K]{ID: item, Err: c.failed})
			continue
		}
		s.out.Successes = append(s.out.Successes, body.value)
	}
	return nil
}

// itemWrite runs the body of one item of a bulk write.
type itemWrite[K comparable, T any] struct {
	w     BulkWriter[K, T]
	item  K
	value T
}

func (s *itemWrite[K, T]) around(ctx context.Context, c *call, next chain) error {
	v, err := s.w.Write(ctx, c.tx, s.item)
	if err != nil {
		return err
	}
	s.value = v
	return next.run(ctx, c)
}

// bulkRead decides every item and reads each allowed item in its own savepoint.
type bulkRead[K comparable, T any] struct {
	r   BulkReader[K, T]
	req rbac.BulkRequirement
	out query.Partial[K, T]
}

func (s *bulkRead[K, T]) around(ctx context.Context, c *call, _ chain) error {
	items := s.r.Items()
	targets := make([][]entity.RuntimeID, len(items))
	for i, item := range items {
		targets[i] = s.r.Targets(item)
	}
	denied, err := c.denied(ctx, s.req.Op, bulkKeys(s.req.Kind, targets))
	if err != nil {
		return err
	}
	for i, item := range items {
		if anyDenied(denied, targets[i]) {
			s.out.Failed = append(s.out.Failed, query.Failure[K]{ID: item, Err: forbidden(s.req.Op.Operation)})
			continue
		}
		var value T
		err := pgx.BeginFunc(ctx, c.tx, func(sp pgx.Tx) error {
			v, err := s.r.Read(ctx, sp, item)
			value = v
			return err
		})
		if err != nil {
			s.out.Failed = append(s.out.Failed, query.Failure[K]{ID: item, Err: err})
			continue
		}
		s.out.Successes = append(s.out.Successes, value)
	}
	return nil
}

// nestedRead decides the parents and the targets of their rows, then reads once.
type nestedRead[I ID, T any] struct {
	r   NestedReader[I, T]
	req rbac.NestedRequirement
	out query.Partial[I, T]
}

func (s *nestedRead[I, T]) around(ctx context.Context, c *call, _ chain) error {
	parents := s.r.Parents()
	op := s.req.Op
	keys := make([]entity.RuntimeID, len(parents))
	for i, id := range parents {
		keys[i] = id.Runtime()
	}
	denied, err := c.denied(ctx, op, keys)
	if err != nil {
		return err
	}
	allowed := make([]I, 0, len(parents))
	for _, id := range parents {
		if _, no := denied[id.Runtime()]; no {
			s.out.Failed = append(s.out.Failed, query.Failure[I]{ID: id, Err: forbidden(op.Operation)})
			continue
		}
		allowed = append(allowed, id)
	}
	if len(allowed) == 0 {
		return nil
	}
	all, err := c.env.Gate.Unrestricted(ctx, op.Operation)
	if err != nil {
		return err
	}
	readable := Readable{All: all}
	if !all {
		targets, err := s.r.Targets(ctx, c.tx, allowed)
		if err != nil {
			return err
		}
		if targets = sortedUnique(targets); len(targets) > 0 {
			decision, err := c.env.Gate.Bulk(ctx, c.tx, op, targets)
			if err != nil {
				return err
			}
			readable.IDs = decision.Allowed
		}
	}
	s.out.Successes, err = s.r.Read(ctx, c.tx, allowed, readable)
	return err
}

// scopeEachRead decides the parents as scopes, then reads once for the parents that passed.
type scopeEachRead[I ID, T any] struct {
	r   ScopeEachReader[I, T]
	req rbac.ScopeEachRequirement
	out []T
}

func (s *scopeEachRead[I, T]) around(ctx context.Context, c *call, _ chain) error {
	parents := s.r.Parents()
	keys := make([]entity.RuntimeID, len(parents))
	for i, id := range parents {
		keys[i] = id.Runtime()
	}
	decision, err := c.env.Gate.ScopeEach(ctx, c.tx, s.req.Op, keys)
	if err != nil {
		return err
	}
	passed := make(map[entity.RuntimeID]struct{}, len(decision.Allowed))
	for _, id := range decision.Allowed {
		passed[id] = struct{}{}
	}
	var read []T
	if len(decision.Allowed) > 0 {
		read, err = s.r.Read(ctx, c.tx, Granted{Scopes: decision.Allowed})
		if err != nil {
			return err
		}
		if len(read) != len(decision.Allowed) {
			return fmt.Errorf("scope each read of %s: %d lists for %d parents", s.req.Op.EntityType, len(read), len(decision.Allowed))
		}
	}
	s.out = make([]T, len(parents))
	next := 0
	for i, id := range parents {
		if _, ok := passed[keys[i]]; !ok {
			s.out[i] = s.r.Empty(id)
			continue
		}
		s.out[i] = read[next]
		next++
	}
	return nil
}
