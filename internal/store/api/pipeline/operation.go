package pipeline

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// Write runs one write as one transaction: caller, guard, position, tx, audit, gate, body. The
// error of the gate or the body is returned after the commit, with its audit entry. The gate
// decides the requirement, then the References of the writer when it has them.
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
	c.owners, _ = w.(FieldOwnerResolver)
	if _, only := req.(rbac.SuperadminRequirement); only && c.detail == "" {
		c.detail = "superadmin only"
	}
	refs := referencesOf(w)
	_, own := w.(OwnActor)
	_, session := w.(LoginSessionOnly)
	_, c.ownRows = w.(OwnRowsOnly)
	body := &writeBody[T]{w: w}
	steps := chain{writeCaller{}, guard{err: validateAll(req, refs)}, position{}, writeTx{}, auditStep{}, gateStep{req: req, refs: refs, own: own, session: session}, body}
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	if c.failed != nil {
		return zero, c.failed
	}
	return body.value, nil
}

// Read runs one read as one transaction on the pool of its read target: caller, guard, tx,
// gate, body. It records no audit entry and no write position. The gate decides the
// requirement, then the References of the reader when it has them. A read whose requirement
// is a write permission, as the send of a test message is, is the gate of an operation whose
// work runs after the read returns; it records nothing either.
func Read[T any](ctx context.Context, env Env, r Reader[T]) (T, error) {
	var zero T
	req := r.Requirement()
	c := &call{env: env, op: req.Operation()}
	c.owners, _ = r.(FieldOwnerResolver)
	refs := referencesOf(r)
	body := &readBody[T]{r: r}
	steps := chain{readCaller{}, guard{err: validateAll(req, refs)}, readTx{target: r.ReadTarget()}, gateStep{req: req, refs: refs}, body}
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	return body.value, nil
}

// ReadPublic runs a read with no gate decision (PublicReader) as one transaction on the pool of
// its read target: guard, tx, body. It needs no actor and records no audit entry. The pool is
// picked without write positions, so the standby serves a ReadStandby read whenever it is up to
// date. Only a READ is read this way; any other permission is an error.
func ReadPublic[T any](ctx context.Context, env Env, r PublicReader[T]) (T, error) {
	var zero T
	op := r.Operation()
	c := &call{env: env, op: op}
	var g guard
	if op.Permission != rbac.PermissionRead {
		g.err = auditError("a public read is a READ")
	}
	body := &publicBody[T]{r: r}
	steps := chain{g, readTx{target: r.ReadTarget(), anonymous: true}, body}
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	return body.value, nil
}

// ReadSignedIn runs a read any acting user may do as one transaction on the pool of its read
// target: caller, guard, tx, body. It makes no gate decision and records no audit entry. Only
// a READ is read this way; any other permission is an error.
func ReadSignedIn[T any](ctx context.Context, env Env, r SignedInReader[T]) (T, error) {
	var zero T
	op := r.Operation()
	c := &call{env: env, op: op}
	var g guard
	if op.Permission != rbac.PermissionRead {
		g.err = auditError("a signed-in read is a READ")
	}
	body := &signedInBody[T]{r: r}
	steps := chain{readCaller{}, g, readTx{target: r.ReadTarget()}, body}
	if err := steps.run(ctx, c); err != nil {
		return zero, err
	}
	return body.value, nil
}

// ReadSignedInBulk is ReadSignedIn for several items: each item is read in its own savepoint,
// and one that fails is in Failed, as in ReadBulk. No item is InvalidInput, and so is an item
// named twice.
func ReadSignedInBulk[K comparable, T any](ctx context.Context, env Env, r SignedInBulkReader[K, T]) (query.Partial[K, T], error) {
	op := r.Operation()
	items := r.Items()
	c := &call{env: env, op: op}
	var g guard
	switch {
	case op.Permission != rbac.PermissionRead:
		g.err = auditError("a signed-in read is a READ")
	case len(items) == 0:
		g.err = invalidInput(op, "no entity is named")
	case hasDuplicate(items):
		g.err = invalidInput(op, "an entity is named twice")
	}
	body := &signedInBulkBody[K, T]{r: r}
	steps := chain{readCaller{}, g, readTx{target: r.ReadTarget()}, body}
	if err := steps.run(ctx, c); err != nil {
		return query.Partial[K, T]{}, err
	}
	return body.out, nil
}

// WriteBulk runs a partial bulk write as one transaction. Gate.Bulk decides the targets of
// every item first; an item with a denied end is a failure with a Forbidden error and its
// body does not run. Each other item runs the audit and body steps in its own savepoint,
// so its failure undoes only its own writes. The items run in the order of their ids
// (lockOrder; field rows by owner first unless the writer is IDOrdered), so two writes lock the
// items they share in the same order; the answer keeps the
// order of the request, and the entries are recorded in it. The time of an entry is when its
// item ran. Every item gets an entry, and the entries share the action id. The description of an entry ends with the AuditDetail of the writer
// and the AuditItemDetail of its item, when it has them. A failure of an item is not an error of the call. No item is an
// empty result with no entry; an item named twice is InvalidInput with no entry.
func WriteBulk[K comparable, T any](ctx context.Context, env Env, w BulkWriter[K, T]) (query.Partial[K, T], error) {
	req := w.Requirement()
	items := w.Items()
	c := &call{env: env, op: req.Op.Operation, kind: bulkActionKind(req.Kind), bulkKind: req.Kind}
	if d, ok := w.(AuditDetailer); ok {
		c.detail = d.AuditDetail()
	}
	body := &bulkWrite[K, T]{w: w, req: req}
	steps := chain{writeCaller{}, bulkGuard(req, items, targetCounts(req.Kind, w, items), false), position{}, writeTx{}, body}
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
	c := &call{env: env, op: req.Op.Operation, bulkKind: req.Kind}
	body := &bulkRead[K, T]{r: r, req: req}
	steps := chain{readCaller{}, bulkGuard(req, items, targetCounts(req.Kind, r, items), true), readTx{target: r.ReadTarget()}, body}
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

// NestedSessionReader reads the sessions under several parents, one of the lists a NestedReader
// would read, with the READ of each session decided by a condition of the statement instead of
// by the ids of the sessions.
type NestedSessionReader[I ID, T any] interface {
	Requirement() rbac.NestedRequirement
	ReadTarget() db.ReadTarget
	// Parents are the parents in request order.
	Parents() []I
	// Read returns one answer per parent of parents, in order. readable is the condition of the
	// sessions the acting user may read, on schema.SessionsID; it is no condition for a user that
	// reads every session. The statement that reads the sessions holds it.
	Read(ctx context.Context, tx pgx.Tx, parents []I, readable search.Cond) ([]T, error)
}

// ReadNestedSessions is ReadNested for a list of sessions: it decides the parents the same way
// and passes the sessions the acting user may read as a condition, so it reads no session id to
// decide them.
func ReadNestedSessions[I ID, T any](ctx context.Context, env Env, r NestedSessionReader[I, T]) (query.Partial[I, T], error) {
	return readNestedBy(ctx, env, r, (*call).readableSessions)
}

// NestedReadableReader is NestedSessionReader for the rows of another entity: the reader names
// the condition of the rows the acting user may read, and Read gets it, or no condition.
type NestedReadableReader[I ID, T any] interface {
	NestedSessionReader[I, T]
	// ReadableBy is the condition of the rows the user may read (search.ReadableEntity).
	ReadableBy(user entity.UserID) search.Cond
}

// ReadNestedReadable is ReadNestedSessions for a list of the rows of the entity r names.
func ReadNestedReadable[I ID, T any](ctx context.Context, env Env, r NestedReadableReader[I, T]) (query.Partial[I, T], error) {
	return readNestedBy(ctx, env, r, func(c *call, ctx context.Context, op rbac.Operation) (search.Cond, error) {
		return c.readableBy(ctx, op, r.ReadableBy)
	})
}

// readNestedBy decides the parents of a nested read and passes the condition of cond to it.
func readNestedBy[I ID, T any](ctx context.Context, env Env, r NestedSessionReader[I, T], cond readableCondOf) (query.Partial[I, T], error) {
	req := r.Requirement()
	parents := r.Parents()
	c := &call{env: env, op: req.Op.Operation}
	body := &nestedConditionRead[I, T]{r: r, req: req, cond: cond}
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

// targetCounts is the number of targets of each item. An item of field owners names none: its
// owner is read in the transaction.
func targetCounts[K comparable](kind rbac.BulkKind, e targetsOf[K], items []K) []int {
	counts := make([]int, len(items))
	if kind == rbac.BulkFieldOwners {
		return counts
	}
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
	if req.Kind == rbac.BulkFieldOwners {
		return guard{}
	}
	for _, n := range targets {
		if n != want {
			return guard{err: invalidInput(req.Op.Operation, noun+" does not name its entities")}
		}
	}
	return guard{}
}

// bulkTargets is the targets of every item: what Targets names, or the owners the resolver
// reads for the items of field owners.
func bulkTargets[K comparable](ctx context.Context, c *call, e targetsOf[K], items []K) ([][]entity.RuntimeID, error) {
	targets := make([][]entity.RuntimeID, len(items))
	if c.bulkKind != rbac.BulkFieldOwners {
		for i, item := range items {
			targets[i] = e.Targets(item)
		}
		return targets, nil
	}
	resolver, ok := e.(BulkFieldOwnerResolver[K])
	if !ok {
		return nil, auditError("the " + string(c.op.EntityType) + " bulk operation does not resolve the owners of its field rows")
	}
	owners, err := resolver.FieldOwners(ctx, c.tx, items)
	if err != nil {
		return nil, err
	}
	if len(owners) != len(items) {
		return nil, auditError(fmt.Sprintf("field owners of %s: %d owners for %d items", c.op.EntityType, len(owners), len(items)))
	}
	for i, owner := range owners {
		targets[i] = []entity.RuntimeID{owner}
	}
	return targets, nil
}

// joinDetail joins the details of a run and of an item.
func joinDetail(run, item string) string {
	switch {
	case run == "":
		return item
	case item == "":
		return run
	}
	return run + ", " + item
}

// referencesOf is the References of an operation, or none.
func referencesOf(op interface{ Requirement() rbac.Requirement }) []rbac.Requirement {
	if r, ok := op.(Referencer); ok {
		return r.References()
	}
	return nil
}

// validateAll rejects an invalid requirement or reference before the transaction.
func validateAll(req rbac.Requirement, refs []rbac.Requirement) error {
	if err := validate(req); err != nil {
		return err
	}
	return validateReferences(refs)
}

// bulkWrite decides every item and runs the audit and body steps of each allowed item.
type bulkWrite[K comparable, T any] struct {
	w   BulkWriter[K, T]
	req rbac.BulkRequirement
	out query.Partial[K, T]
}

func (s *bulkWrite[K, T]) around(ctx context.Context, c *call, _ chain) error {
	s.out = query.Partial[K, T]{}
	items := s.w.Items()
	targets, err := bulkTargets(ctx, c, s.w, items)
	if err != nil {
		return err
	}
	denied, err := c.denied(ctx, s.req.Op, bulkKeys(s.req.Kind, targets))
	if err != nil {
		return err
	}
	var owners [][]entity.RuntimeID
	if _, byID := s.w.(IDOrdered); s.req.Kind == rbac.BulkFieldOwners && !byID {
		owners = targets
	}
	runDetail := c.detail
	itemDetailer, _ := s.w.(ItemAuditDetailer[K])
	recorder := c.env.Audit
	results := make([]itemResult[T], len(items))
	for _, i := range lockOrder(items, owners) {
		item, r := items[i], &results[i]
		shape := itemShape(s.req.Kind, targets[i])
		c.targets, c.scopes, c.failed = shape.targets, shape.scopes, nil
		c.detail = runDetail
		if itemDetailer != nil {
			c.detail = joinDetail(runDetail, itemDetailer.AuditItemDetail(item))
		}
		c.env.Audit = &r.entries
		body := &itemWrite[K, T]{w: s.w, item: item}
		if anyDenied(denied, targets[i]) {
			c.failed = forbidden(s.req.Op.Operation)
			o := outcome{result: audit.Refused, err: c.failed, started: time.Now()}
			if err := c.env.Audit.Record(ctx, c.tx, c.entry(o, c.targets, c.scopes)); err != nil {
				return err
			}
		} else if err := (chain{auditStep{}, body}).run(ctx, c); err != nil {
			return err
		}
		r.value, r.failed = body.value, c.failed
	}
	c.env.Audit = recorder
	for i, r := range results {
		for _, e := range r.entries {
			if err := recorder.Record(ctx, c.tx, e); err != nil {
				return err
			}
		}
		if r.failed != nil {
			s.out.Failed = append(s.out.Failed, query.Failure[K]{ID: items[i], Err: r.failed})
			continue
		}
		s.out.Successes = append(s.out.Successes, r.value)
	}
	return nil
}

// itemResult is how one item of a bulk write ended, with the entries to record.
type itemResult[T any] struct {
	value   T
	failed  error
	entries heldEntries
}

// heldEntries is an audit.Recorder that keeps the entries of an item until every item ran.
type heldEntries []audit.Entry

func (h *heldEntries) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	*h = append(*h, e)
	return nil
}

// lockOrder is the positions of items in the order of their ids. An item is an id or a struct
// of ids, and its printed form orders it the same in every request: by the first field of a
// struct, then the next. An item type whose body locks what one of its ids names puts that id
// first. owners, when not nil, orders each item by its owner first: the field rows of a body
// that may lock the owner, so it does so in the order of the owners.
func lockOrder[K comparable](items []K, owners [][]entity.RuntimeID) []int {
	keys := make([]string, len(items))
	order := make([]int, len(items))
	for i, item := range items {
		keys[i], order[i] = fmt.Sprint(item), i
		if owners != nil {
			keys[i] = fmt.Sprint(owners[i]) + keys[i]
		}
	}
	slices.SortFunc(order, func(a, b int) int { return strings.Compare(keys[a], keys[b]) })
	return order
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
	if t, ok := s.w.(BulkAuditTargeter[K, T]); ok {
		c.learned = t.AuditTargets(s.item, v)
	}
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
	targets, err := bulkTargets(ctx, c, s.r, items)
	if err != nil {
		return err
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

// publicBody runs the body of a PublicReader.
type publicBody[T any] struct {
	r     PublicReader[T]
	value T
}

func (s *publicBody[T]) around(ctx context.Context, c *call, next chain) error {
	v, err := s.r.Read(ctx, c.tx, Public{Scope: c.env.Gate.PublicID()})
	if err != nil {
		return err
	}
	s.value = v
	return next.run(ctx, c)
}

// signedInBody runs the body of a SignedInReader.
type signedInBody[T any] struct {
	r     SignedInReader[T]
	value T
}

func (s *signedInBody[T]) around(ctx context.Context, c *call, next chain) error {
	v, err := s.r.Read(ctx, c.tx)
	if err != nil {
		return err
	}
	s.value = v
	return next.run(ctx, c)
}

// signedInBulkBody reads each item of a SignedInBulkReader in its own savepoint.
type signedInBulkBody[K comparable, T any] struct {
	r   SignedInBulkReader[K, T]
	out query.Partial[K, T]
}

func (s *signedInBulkBody[K, T]) around(ctx context.Context, c *call, next chain) error {
	// A checked request runs no statement, so the call fails and not each item.
	if checktx.IsTx(c.tx) {
		return checktx.Err()
	}
	for _, item := range s.r.Items() {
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
	return next.run(ctx, c)
}

// nestedRead decides the parents and the targets of their rows, then reads once.
type nestedRead[I ID, T any] struct {
	r   NestedReader[I, T]
	req rbac.NestedRequirement
	out query.Partial[I, T]
}

func (s *nestedRead[I, T]) around(ctx context.Context, c *call, _ chain) error {
	op := s.req.Op
	decided, err := decideParents(ctx, c, op, s.r.Parents())
	if err != nil {
		return err
	}
	s.out.Failed = decided.failed
	allowed := decided.allowed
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

// parentDecision is the parents of a nested read split by the READ of each.
type parentDecision[I ID] struct {
	allowed []I
	failed  []query.Failure[I]
}

func decideParents[I ID](ctx context.Context, c *call, op rbac.BulkOp, parents []I) (parentDecision[I], error) {
	keys := make([]entity.RuntimeID, len(parents))
	for i, id := range parents {
		keys[i] = id.Runtime()
	}
	denied, err := c.denied(ctx, op, keys)
	if err != nil {
		return parentDecision[I]{}, err
	}
	d := parentDecision[I]{allowed: make([]I, 0, len(parents))}
	for _, id := range parents {
		if _, no := denied[id.Runtime()]; no {
			d.failed = append(d.failed, query.Failure[I]{ID: id, Err: forbidden(op.Operation)})
			continue
		}
		d.allowed = append(d.allowed, id)
	}
	return d, nil
}

// readableCondOf is the condition of the rows the acting user may read for op.
type readableCondOf func(c *call, ctx context.Context, op rbac.Operation) (search.Cond, error)

// nestedConditionRead decides the parents, then reads once with the condition of the rows.
type nestedConditionRead[I ID, T any] struct {
	r    NestedSessionReader[I, T]
	req  rbac.NestedRequirement
	cond readableCondOf
	out  query.Partial[I, T]
}

func (s *nestedConditionRead[I, T]) around(ctx context.Context, c *call, _ chain) error {
	op := s.req.Op
	decided, err := decideParents(ctx, c, op, s.r.Parents())
	if err != nil {
		return err
	}
	s.out.Failed = decided.failed
	allowed := decided.allowed
	if len(allowed) == 0 {
		return nil
	}
	readable, err := s.cond(c, ctx, op.Operation)
	if err != nil {
		return err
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
	granted := Granted{Scopes: decision.Allowed}
	passed := make(map[entity.RuntimeID]struct{}, len(granted.Scopes))
	for _, id := range granted.Scopes {
		passed[id] = struct{}{}
	}
	var read []T
	if len(granted.Scopes) > 0 {
		var err error
		read, err = s.r.Read(ctx, c.tx, granted)
		if err != nil {
			return err
		}
		if len(read) != len(granted.Scopes) {
			return fmt.Errorf("scope each read of %s: %d lists for %d parents", s.req.Op.EntityType, len(read), len(granted.Scopes))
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
