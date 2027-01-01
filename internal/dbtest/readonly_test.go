package dbtest

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// readOnlyViolation is the SQLSTATE read_only_sql_transaction.
const readOnlyViolation = "25006"

func TestReadOnlyRejectsAWrite(t *testing.T) {
	t.Parallel()
	pool := ReadOnly(t)
	// A connection without the settings of the pool is read-only too.
	conn, err := pgx.Connect(t.Context(), URL(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()

	writers := map[string]interface {
		Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	}{"the pool": pool, "another connection": conn}
	for name, w := range writers {
		_, err := w.Exec(t.Context(), "INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ('x', 'count')")
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); !ok || pgErr.Code != readOnlyViolation {
			t.Errorf("insert through %s: error = %v, want SQLSTATE %s", name, err, readOnlyViolation)
		}
	}
}
