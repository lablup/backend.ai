package pipeline

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

type checkOnlyKey struct{}

// CheckOnly returns a context for a read that checks its input and runs no statement: the read
// opens no transaction and makes no gate decision, its body gets a transaction that answers
// every statement with ErrCheckOnly, and a requirement of scopes grants them. The body builds
// its conditions and statements as it does for a real read, so a request the store rejects
// (errcode.InvalidInput) fails with that error, and a request it accepts fails with
// ErrCheckOnly where the first statement would run. The schema input test of the manager uses
// it to check the API without a database; no request path sets it.
func CheckOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, checkOnlyKey{}, true)
}

func checkOnly(ctx context.Context) bool {
	v, _ := ctx.Value(checkOnlyKey{}).(bool)
	return v
}

// ErrCheckOnly is the error of a statement of a read under CheckOnly.
func ErrCheckOnly() error {
	return errcode.NewSystem("pipeline", "check-only", errcode.Internal).WithMsg("the read runs no statement")
}

// checkTx is the transaction of a read under CheckOnly. A method it does not define panics.
type checkTx struct{ pgx.Tx }

func (checkTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, ErrCheckOnly()
}

func (checkTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, ErrCheckOnly()
}

func (checkTx) QueryRow(context.Context, string, ...any) pgx.Row { return checkRow{} }

func (checkTx) Begin(context.Context) (pgx.Tx, error) { return nil, ErrCheckOnly() }

type checkRow struct{}

func (checkRow) Scan(...any) error { return ErrCheckOnly() }

// checkGranted is what the gate grants under CheckOnly: the scopes of the requirement.
func checkGranted(req rbac.Requirement) Granted {
	if s, ok := req.(rbac.ScopeRequirement); ok {
		return Granted{Scopes: s.Scopes}
	}
	return Granted{}
}
