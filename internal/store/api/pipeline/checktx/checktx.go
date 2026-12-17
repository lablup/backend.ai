// Package checktx is the support of a read that checks its input and runs no statement. A
// context from With makes the pipeline open no transaction for a read and make no gate decision,
// and hands the body a Tx whose statements fail with Err. A write under it fails with Err before
// its transaction. The search frame calls Reached once it has built a statement, so a caller
// tells a request that the store checked up to its search statement from one that failed
// earlier, on a statement of its own.
//
// Only the schema input test of the manager calls With; the forbidigo rule of .golangci.yml
// rejects it in any other file. A request path never sets it.
package checktx

import (
	"context"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

type key struct{}

// Mark records whether the body reached a search statement.
type Mark struct{ reached atomic.Bool }

// Reached reports whether a search statement was built under the context of the Mark.
func (m *Mark) Reached() bool { return m.reached.Load() }

// With returns the check-only context and the Mark of the request that runs under it.
func With(ctx context.Context) (context.Context, *Mark) {
	m := &Mark{}
	return context.WithValue(ctx, key{}, m), m
}

// Active reports whether ctx is a check-only context.
func Active(ctx context.Context) bool {
	_, ok := ctx.Value(key{}).(*Mark)
	return ok
}

// Reached records that a search statement was built. It does nothing outside a check-only context.
func Reached(ctx context.Context) {
	if m, ok := ctx.Value(key{}).(*Mark); ok {
		m.reached.Store(true)
	}
}

// Err is the error of a statement of a check-only read, and of a write.
func Err() error {
	return errcode.NewSystem("pipeline", "check-only", errcode.Internal).WithMsg("a check-only request runs no statement")
}

// Tx is the transaction of a read under a check-only context: every statement fails with Err.
// A method it does not define panics.
type Tx struct{ pgx.Tx }

// IsTx reports whether tx is a Tx.
func IsTx(tx pgx.Tx) bool {
	_, ok := tx.(Tx)
	return ok
}

func (Tx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, Err()
}

func (Tx) Query(context.Context, string, ...any) (pgx.Rows, error) { return nil, Err() }

func (Tx) QueryRow(context.Context, string, ...any) pgx.Row { return row{} }

func (Tx) Begin(context.Context) (pgx.Tx, error) { return nil, Err() }

type row struct{}

func (row) Scan(...any) error { return Err() }
