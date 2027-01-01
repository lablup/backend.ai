package app_test

import (
	"net/http"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// Each refused login leaves its count in the database, and the login over the allowed count
// is blocked.
func TestARefusedLoginKeepsItsFailureCountAndTheLimitBlocks(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	url := startedServerOn(t, pool) + app.APIPrefix + "/v2/auth/login"
	const body = `{"slug":"password","username":"nobody@example.com","password":"wrong"}`
	count := func() (n int) {
		if err := pool.QueryRow(t.Context(), `SELECT COALESCE(sum(fail_count), 0) FROM login_failures WHERE login_name = 'nobody@example.com'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for i := 1; i <= loginfailure.DefaultAllowedFailCount; i++ {
		wantStatus(t, "a wrong password", as(t, "").do(http.MethodPost, url, body), http.StatusUnauthorized)
		if n := count(); n != i {
			t.Fatalf("count after %d refused logins = %d", i, n)
		}
	}
	wantStatus(t, "over the limit", as(t, "").do(http.MethodPost, url, body), http.StatusTooManyRequests)
	if n := count(); n != loginfailure.DefaultAllowedFailCount {
		t.Fatalf("count after a blocked login = %d, want %d", n, loginfailure.DefaultAllowedFailCount)
	}
}
