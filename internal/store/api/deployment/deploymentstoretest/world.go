package deploymentstoretest

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// World is the rows of the database the components of a test refer to.
type World struct {
	Pool    *pgxpool.Pool
	Project uuid.UUID
	Group   uuid.UUID
	Variant uuid.UUID
}

func suffix() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}

// scan runs a query of one id.
func (w *World) scan(t *testing.T, sql string, args pgx.NamedArgs) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	if err := w.Pool.QueryRow(t.Context(), sql, args).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// exec runs a statement.
func (w *World) exec(t *testing.T, sql string, args pgx.NamedArgs) {
	t.Helper()
	if _, err := w.Pool.Exec(t.Context(), sql, args); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
