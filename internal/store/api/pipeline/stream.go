package pipeline

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline/checktx"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

// StreamReader is one export: the requirement of the search it exports, the pool it reads from, the
// operation and the request its audit entry names, and the preparation of the stream.
type StreamReader[T any] interface {
	// Requirement is the requirement of the matching search, so the export is allowed to
	// whoever may run that search.
	Requirement() rbac.Requirement
	ReadTarget() db.ReadTarget
	// ExportOperation is the operation of the audit entry of a successful export.
	ExportOperation() rbac.Operation
	// Request is the fields, the limit and the filter the audit entry describes.
	Request() export.Request
	// Open counts the rows the search matches and prepares their iteration, in the transaction of
	// the gate. g holds the scopes the gate granted.
	Open(ctx context.Context, tx pgx.Tx, g Granted) (export.Stream[T], error)
}

// ReadStream runs one export: caller, guard, tx (read target), gate, body, then the audit entry. The
// body opens the stream, calls Begin of sink with the number of rows the search matches and
// calls Write for each row, then End, all in the transaction of the gate; an error of Begin stops
// the export before the first row. The audit entry is written in a transaction of its own after
// the read committed, and only for an export whose End returned nil, so the last rows were sent: a
// refusal or a failure records none, as a read does not. A failure to record is returned although
// the rows were sent.
func ReadStream[T any](ctx context.Context, env Env, r StreamReader[T], sink export.Sink[T]) error {
	if env.Audit == nil {
		return auditError("the export has no audit recorder")
	}
	req := r.Requirement()
	shape, err := exportShape(req)
	if err != nil {
		return err
	}
	run, err := begin(ctx, r.ExportOperation(), shape.kind)
	if err != nil {
		return err
	}
	c := &call{env: env, op: req.Operation(), kind: shape.kind, run: run, targets: shape.targets, scopes: shape.scopes}
	c.owners, _ = r.(FieldOwnerResolver)
	refs := referencesOf(r)
	body := &streamBody[T]{r: r, sink: sink}
	started := time.Now()
	steps := chain{guard{err: validateAll(req, refs)}, streamTx{target: r.ReadTarget()}, gateStep{req: req, refs: refs}, body}
	if err := steps.run(ctx, c); err != nil {
		return err
	}
	c.detail = fmt.Sprintf("%s, rows=%d", r.Request().Summary(), body.rows)
	o := outcome{result: audit.Succeeded, started: started, took: time.Since(started)}
	// The rows are sent: the entry is written even when the client left meanwhile.
	return chain{position{}, writeTx{}, exportEntry{o: o}}.run(context.WithoutCancel(ctx), c)
}

// exportShape is the audit shape of the entry of an export: the shape of the requirement of its
// search. A field requirement (the search of the records of a target) names its owners as scopes.
func exportShape(req rbac.Requirement) (auditShape, error) {
	f, ok := req.(rbac.FieldRequirement)
	if !ok {
		return shapeOf(req)
	}
	scopes := make([]entity.RuntimeID, len(f.Owners))
	for i, o := range f.Owners {
		scopes[i] = o.ID
	}
	return auditShape{kind: audit.KindScope, scopes: scopes}, nil
}

// streamBody opens the stream and sends its rows to the sink.
type streamBody[T any] struct {
	r    StreamReader[T]
	sink export.Sink[T]
	rows int
}

func (s *streamBody[T]) around(ctx context.Context, c *call, next chain) error {
	stream, err := s.r.Open(ctx, c.tx, c.granted)
	if err != nil {
		return err
	}
	if err := s.sink.Begin(stream.Total()); err != nil {
		return err
	}
	rows, err := stream.Rows(ctx, s.r.Request().Limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := s.sink.Write(rows.Item()); err != nil {
			return err
		}
		s.rows++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if err := s.sink.End(); err != nil {
		return err
	}
	return next.run(ctx, c)
}

// exportEntry records the entry of a successful export in the transaction of the step before.
type exportEntry struct {
	o outcome
}

func (s exportEntry) around(ctx context.Context, c *call, next chain) error {
	if err := c.env.Audit.Record(ctx, c.tx, c.entry(s.o, c.targets, c.scopes)); err != nil {
		return err
	}
	return next.run(ctx, c)
}

// streamTx is readTx for an export: the pool acquire, BEGIN, the gate and the body run under ctx, so
// the time limit of the export and a client that left stop them. The commit or the rollback runs
// beyond the cancellation of ctx: the rows are sent, and the audit entry that follows needs the
// read to have ended cleanly.
type streamTx struct {
	target db.ReadTarget
}

func (s streamTx) around(ctx context.Context, c *call, next chain) error {
	if checktx.Active(ctx) {
		c.tx = checktx.Tx{}
		return next.run(ctx, c)
	}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	tx, err := c.env.readPool(ctx, s.target).BeginTx(ctx, opts)
	if err != nil {
		return err
	}
	c.tx = tx
	done := context.WithoutCancel(ctx)
	defer func() { _ = tx.Rollback(done) }()
	if err := next.run(ctx, c); err != nil {
		return err
	}
	return tx.Commit(done)
}
