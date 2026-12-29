package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// testPassword is the made-up password the hashes of users.go are of.
const testPassword = "v1-test-password"

// migrated is a v1 database of kind with the rows of the areas, after the migrations.
func migrated(t *testing.T, kind schemaKind) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	args := []string{"-schema", string(kind), "-database-url", dbtest.URL(t, pool), "-schema-dir", "schema"}
	if err := run(t.Context(), args, io.Discard, time.Now()); err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrate.UpFS(t.Context(), sqlDB, mustAfter0001(t)); err != nil {
		t.Fatal(err)
	}
	return pool
}

// startManager runs the assembly of the Manager on the database of pool and returns the URL of
// its login route.
func startManager(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	c, err := app.Options{ListenAddr: "127.0.0.1:0", Postgres: db.Options{URL: dbtest.URL(t, pool)}}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return "http://" + s.Addr().String() + "/api/v2/auth/login"
}

// login sends a password login and returns the status code and the step of the answer.
func login(t *testing.T, url, email string) (int, string) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"slug": "password", "username": email, "password": testPassword})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Status string `json:"status"`
	}
	if resp.StatusCode == http.StatusOK {
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
	}
	return resp.StatusCode, out.Status
}

func TestLoginOnAnUpgradedDatabase(t *testing.T) {
	t.Parallel()
	for _, kind := range []schemaKind{freshSchema, upgradedSchema} {
		t.Run(string(kind), func(t *testing.T) {
			t.Parallel()
			url := startManager(t, migrated(t, kind))
			for _, name := range []string{"bcrypt", "sha256", "sha3", "pbkdf2", "pbkdf2-sha3"} {
				if code, step := login(t, url, name+"@example.com"); code != http.StatusOK || step != "authenticated" {
					t.Errorf("%s: status = %d, step = %q, want authenticated", name, code, step)
				}
			}
			// The second factor of a user stays asked for.
			if code, step := login(t, url, "totp@example.com"); code != http.StatusOK || step != "second_factor_required" {
				t.Errorf("totp: status = %d, step = %q, want second_factor_required", code, step)
			}
			// The state of a user refuses it with 403, and a user with no password with 401.
			for name, want := range map[string]int{
				"inactive": http.StatusForbidden, "deleted": http.StatusForbidden, "before-verification": http.StatusForbidden,
				"purging": http.StatusForbidden, "plain": http.StatusUnauthorized,
			} {
				if code, step := login(t, url, name+"@example.com"); code != want {
					t.Errorf("%s: status = %d, step = %q, want %d", name, code, step, want)
				}
			}
		})
	}
}
