package pipeline

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// call is the state of one run of an operation that its steps share.
type call struct {
	env  Env
	op   rbac.Operation
	kind audit.ActionKind
	// bulkKind is what an item of a bulk call names.
	bulkKind rbac.BulkKind
	run      run
	// tx is the transaction the next step runs in: the savepoint inside the audit step.
	tx      pgx.Tx
	granted Granted
	// targets and scopes are the entities of the audit entry; learned is what the body
	// added from its result.
	targets, scopes, learned []entity.RuntimeID
	result                   audit.Result
	// failed is the error of the audited steps. It is returned after the commit.
	failed error
	// changed is true when a body changed who holds a permission.
	changed bool
	// detail is added to the description of the audit entry (AuditDetailer).
	detail string
	// owners resolves the owners of a rbac.FieldOwnerRequirement.
	owners FieldOwnerResolver
	// ownRows is OwnRowsOnly of the writer.
	ownRows bool
	// login is what the body of a login write said it changed, and loginStarted when it began.
	login        LoginRecord
	loginStarted time.Time
	// reference is true while a reference is decided: an option of an AnyOf that passes does
	// not change the audit shape, which is the one of the main requirement.
	reference bool
	// mayRerun is true while the transaction is not the last one: a deadlock then rolls all of
	// it back and records nothing.
	mayRerun bool
}

// entry builds the audit entry of an outcome, with the detail of the call.
func (c *call) entry(o outcome, targets, scopes []entity.RuntimeID) audit.Entry {
	e := c.run.entry(o, targets, scopes)
	if c.detail != "" {
		e.Description += " (" + c.detail + ")"
	}
	return e
}

// step runs around the rest of the chain.
type step interface {
	around(ctx context.Context, c *call, next chain) error
}

// chain is the steps of one operation in order. The order of each operation is fixed in
// this package.
type chain []step

func (ch chain) run(ctx context.Context, c *call) error {
	if len(ch) == 0 {
		return nil
	}
	return ch[0].around(ctx, c, ch[1:])
}

// writeCaller reads the actor, the request id, the client address and makes the action id.
// A context without an acting user is Unauthorized and leaves no entry.
type writeCaller struct{}

func (writeCaller) around(ctx context.Context, c *call, next chain) error {
	r, err := begin(ctx, c.op, c.kind)
	if err != nil {
		return err
	}
	c.run = r
	return next.run(ctx, c)
}

// readCaller requires an acting user.
type readCaller struct{}

func (readCaller) around(ctx context.Context, c *call, next chain) error {
	if _, err := userActor(ctx, c.op); err != nil {
		return err
	}
	return next.run(ctx, c)
}

// guard stops a call whose input is invalid before the transaction, with no entry. A bulk
// call with no item stops with an empty result.
type guard struct {
	err   error
	empty bool
}

func (s guard) around(ctx context.Context, c *call, next chain) error {
	if s.err != nil {
		return s.err
	}
	if s.empty {
		return nil
	}
	return next.run(ctx, c)
}

// position records the write position of the acting user after the commit, and the permission
// position when a body changed the permission graph.
type position struct{}

func (position) around(ctx context.Context, c *call, next chain) error {
	if err := next.run(ctx, c); err != nil {
		return err
	}
	c.env.Positions.Record(ctx, c.env.Pools.Primary(), writepos.Written{User: c.run.actor.ActedAs.ID, Permission: c.changed})
	return nil
}

// writeTx runs the rest in a READ COMMITTED transaction on the primary. Writes settle
// contention with row locks and conditional updates. A transaction that ends in a deadlock is
// run again from its start (DeadlockOptions), and the last one ends as it would alone.
type writeTx struct{}

func (writeTx) around(ctx context.Context, c *call, next chain) error {
	if checktx.Active(ctx) {
		return checktx.Err()
	}
	opts := pgx.TxOptions{IsoLevel: pgx.ReadCommitted}
	// Every run starts from the call the outer steps left, so nothing of a run that was rolled
	// back stays.
	before, attempts := *c, c.env.Deadlock.attempts()
	for attempt := 1; ; attempt++ {
		*c = before
		c.mayRerun = attempt < attempts
		err := pgx.BeginTxFunc(ctx, c.env.Pools.Primary(), opts, func(tx pgx.Tx) error {
			c.tx = tx
			return next.run(ctx, c)
		})
		if !c.mayRerun || !db.Deadlocked(err) || c.env.Deadlock.wait(ctx) != nil {
			return err
		}
	}
}

// readTx runs the rest in a REPEATABLE READ READ ONLY transaction on the pool of the read
// target, so the decision and the data come from one snapshot.
type readTx struct {
	target db.ReadTarget
	// anonymous is a read of a caller with no identity: it needs no write position, so the
	// standby serves it whenever it is up to date.
	anonymous bool
}

func (s readTx) around(ctx context.Context, c *call, next chain) error {
	if checktx.Active(ctx) {
		c.tx = checktx.Tx{}
		return next.run(ctx, c)
	}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	var pool *pgxpool.Pool
	if s.anonymous {
		pool = c.env.Pools.Pick(s.target, db.Positions{})
	} else {
		pool = c.env.readPool(ctx, s.target)
	}
	return pgx.BeginTxFunc(ctx, pool, opts, func(tx pgx.Tx) error {
		c.tx = tx
		return next.run(ctx, c)
	})
}

// auditStep runs the rest in a savepoint and records how it ended in the transaction: a
// refusal or a failure leaves no write of the body and its entry still commits. The error
// of the rest is kept in failed, not returned, so the transaction commits; a failure to
// record is returned and rolls back everything. A deadlock of a transaction that runs again is
// returned with no entry.
type auditStep struct{}

func (auditStep) around(ctx context.Context, c *call, next chain) error {
	outer := c.tx
	c.result, c.learned = audit.Failed, nil
	started := time.Now()
	bodyCtx, mark := graph.WithChangeMark(ctx)
	err := pgx.BeginFunc(ctx, outer, func(sp pgx.Tx) error {
		c.tx = sp
		if err := next.run(bodyCtx, c); err != nil {
			return err
		}
		c.result = audit.Succeeded
		return nil
	})
	c.tx = outer
	if c.mayRerun && db.Deadlocked(err) {
		return err
	}
	o := outcome{result: c.result, err: err, started: started, took: time.Since(started)}
	targets := c.targets
	if err != nil {
		// The savepoint did not release: nothing of the body stays.
		if o.result == audit.Succeeded {
			o.result = audit.Failed
		}
	} else {
		c.changed = c.changed || mark.Changed()
		targets = eachOnce(targets, c.learned)
	}
	e := c.entry(o, targets, c.scopes)
	if rerr := c.env.Audit.Record(ctx, outer, e); rerr != nil {
		return rerr
	}
	c.failed = err
	return nil
}

// eachOnce joins the targets of an entry: each entity once, in the order it first appears.
func eachOnce(targets, learned []entity.RuntimeID) []entity.RuntimeID {
	var out []entity.RuntimeID
	for _, t := range slices.Concat(targets, learned) {
		if !slices.Contains(out, t) {
			out = append(out, t)
		}
	}
	return out
}

// gateStep decides the requirement, then each reference in order. Only Forbidden is a
// refusal; any other error of the decision is a failure.
type gateStep struct {
	req  rbac.Requirement
	refs []rbac.Requirement
	// own refuses a request that runs as another user than its requester (OwnActor).
	own bool
	// session refuses a request not authenticated by a login session (LoginSessionOnly).
	session bool
}

// checkGranted is what the gate grants a read under checktx: the scopes of the requirement.
func checkGranted(req rbac.Requirement) Granted {
	if s, ok := req.(rbac.ScopeRequirement); ok {
		return Granted{Scopes: s.Scopes}
	}
	return Granted{}
}

// decideReferences decides each reference after a main requirement that passed (err is nil).
func (s gateStep) decideReferences(ctx context.Context, c *call, err error) error {
	c.reference = true
	defer func() { c.reference = false }()
	for i := 0; err == nil && i < len(s.refs); i++ {
		_, err = c.decide(ctx, s.refs[i])
	}
	return err
}

func (s gateStep) around(ctx context.Context, c *call, next chain) error {
	if checktx.IsTx(c.tx) {
		c.granted = checkGranted(s.req)
		return next.run(ctx, c)
	}
	if s.own && actsAsAnother(ctx) {
		c.result = audit.Refused
		return forbidden(s.req.Operation())
	}
	if s.session && !byLoginSession(ctx) {
		c.result = audit.Refused
		op := s.req.Operation()
		return errcode.NewEntity(op.EntityType, op.CodeOperation, errcode.Forbidden).WithMsg("only a login session may run this operation")
	}
	g, err := c.decide(ctx, s.req)
	err = s.decideReferences(ctx, c, err)
	if err != nil {
		c.result = resultOfGate(err)
		return err
	}
	c.granted = g
	return next.run(ctx, c)
}

// writeBody runs the body of a Writer.
type writeBody[T any] struct {
	w     Writer[T]
	value T
}

func (s *writeBody[T]) around(ctx context.Context, c *call, next chain) error {
	v, err := s.w.Write(ctx, c.tx, c.granted)
	if err != nil {
		return err
	}
	s.value = v
	if t, ok := s.w.(AuditTargeter[T]); ok {
		c.learned = t.AuditTargets(v)
	}
	return next.run(ctx, c)
}

// readBody runs the body of a Reader.
type readBody[T any] struct {
	r     Reader[T]
	value T
}

func (s *readBody[T]) around(ctx context.Context, c *call, next chain) error {
	v, err := s.r.Read(ctx, c.tx, c.granted)
	if err != nil {
		return err
	}
	s.value = v
	return next.run(ctx, c)
}

// byLoginSession reports whether the request was authenticated by a login session.
func byLoginSession(ctx context.Context) bool {
	a, ok := requestctx.ActorFrom(ctx)
	return ok && a.Method == requestctx.AuthMethodLoginSession
}

// actsAsAnother reports whether the request of a user runs as another user than its requester.
func actsAsAnother(ctx context.Context) bool {
	a, ok := requestctx.ActorFrom(ctx)
	return ok && a.Kind == requestctx.ActorKindUser && a.Requester.ID != a.ActedAs.ID
}
