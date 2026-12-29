package workersession_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// The session of a replica keeps the environment variable names with `.` or `-` of the revision
// in its kernel group.
func TestReplicaSessionTakesTheEnvironNamesAKernelTakes(t *testing.T) {
	w := newReplicaWorld(t)
	in := w.replica()
	in.Environ = []byte(`{"a.b":"1","my-var":"2"}`)
	res := w.create(t, in)
	if res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	rows, err := w.e.Pool.Query(t.Context(), `SELECT e.key || '=' || e.value FROM kernel_group_environ e
		JOIN kernels k ON k.kernel_group_id = e.kernel_group_id WHERE k.session_id = $1 ORDER BY e.key`, res.SessionID.UUID())
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.b=1", "my-var=2"}; !slices.Equal(got, want) {
		t.Errorf("environment of the kernel = %v, want %v", got, want)
	}
}

// The replica session and the check of the database take and refuse the names
// resourceopts.EnvironNameRefusal does.
func TestReplicaSessionAndDatabaseRefuseTheEnvironNamesNoKernelTakes(t *testing.T) {
	w := newReplicaWorld(t)
	made := w.replica()
	made.Environ = []byte(`{"A":"1"}`)
	if res := w.create(t, made); res.Rejected != "" {
		t.Fatalf("the session was refused: %s", res.Rejected)
	}
	names := []string{
		"a.b", "my-var", "-a", "_", "a..b", ".a", strings.Repeat("a", 253),
		".", "..", "..x", "1a", "", "a b", "a=b", "a\n", "bootstrap.sh", strings.Repeat("a", 254),
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			refused := resourceopts.EnvironNameRefusal(name) != ""
			environ, err := json.Marshal(map[string]string{name: "1"})
			if err != nil {
				t.Fatal(err)
			}
			in := w.replica()
			in.Environ = environ
			if res := w.create(t, in); (res.Rejected != "") != refused {
				t.Errorf("replica rejected = %q, want refused %v", res.Rejected, refused)
			}
			_, err = w.e.Pool.Exec(t.Context(), `UPDATE kernel_group_environ SET key = $1
				WHERE id = (SELECT id FROM kernel_group_environ ORDER BY id LIMIT 1)`, name)
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) != refused || (err != nil && !refused) {
				t.Errorf("database error = %v, want refused %v", err, refused)
			}
		})
	}
}
