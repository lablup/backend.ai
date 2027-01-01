package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// The stored values are made from v1Password by the Python bcrypt 4.2.1 and hashlib, with the
// salt bytes 0..31, as the v1 manager writes each algorithm.
const v1Password = "v1-test-password"

const v1Salt = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func v1Hashes() map[string]string {
	return map[string]string{
		"bcrypt":          "$2b$04$hH6Y3uQr2urildK7smLcN.5IP0ZuCXHzTOwN5W7OuUTClN0lk1k3a",
		"sha256":          "sha256$1000$" + v1Salt + "$77c12b19ae142a622b35568adbc84380175a22ae943b1cf227190b1d13b7cfb3",
		"sha3_256":        "sha3_256$1000$" + v1Salt + "$d780d339b82cf0ea87d01adec43ae0c3138582ed4675b86d1842e843312efbd6",
		"pbkdf2_sha256":   "pbkdf2_sha256$1000$" + v1Salt + "$df3ae769ebe4bd7de8d4e7cad11fd2f884e32b2d8bc3d0f06bfa7132137c71bb",
		"pbkdf2_sha3_256": "pbkdf2_sha3_256$1000$" + v1Salt + "$47fd1c29083adc8ea8971f6f1fa2da509833743b11c66a13591578a27bbca771",
	}
}

// storedPassword is what a login may change of a user.
type storedPassword struct {
	hash      string
	needs     bool
	changedAt time.Time
}

func readPassword(t *testing.T, pool *pgxpool.Pool, id uuid.UUID) (p storedPassword) {
	t.Helper()
	if err := pool.QueryRow(t.Context(), `SELECT password, need_password_change, password_changed_at FROM users WHERE id = $1`, id).
		Scan(&p.hash, &p.needs, &p.changedAt); err != nil {
		t.Fatal(err)
	}
	return p
}

// A user v1 stored with any of its five algorithms logs in with the password, and the stored
// value becomes pbkdf2_sha256 with the facts of the password change unchanged.
func TestAUserOfEveryV1PasswordHashLogsIn(t *testing.T) {
	t.Parallel()
	pool := migrationtest.New(t)
	url := startedServerOn(t, pool) + app.APIPrefix + "/v2/auth/login"
	login := func(name, password string) reply {
		return as(t, "").do(http.MethodPost, url, `{"slug":"password","username":"`+name+`@example.com","password":"`+password+`"}`)
	}
	add := func(name, stored string) uuid.UUID {
		id := insertUserWithRole(t, pool, name, "user")
		if _, err := pool.Exec(t.Context(), `UPDATE users SET password = $2, email_verified = true WHERE id = $1`, id, stored); err != nil {
			t.Fatal(err)
		}
		return id
	}
	for algorithm, stored := range v1Hashes() {
		t.Run(algorithm, func(t *testing.T) {
			id := add(algorithm, stored)
			before := readPassword(t, pool, id)
			wrong := as(t, "").do(http.MethodPost, url, `{"slug":"password","username":"`+algorithm+`@example.com","password":"wrong"}`)
			wantStatus(t, "a wrong password", wrong, http.StatusUnauthorized)
			if readPassword(t, pool, id).hash != stored {
				t.Error("a wrong password changed the stored value")
			}
			for _, step := range []string{"the password", "the password again"} {
				r := login(algorithm, v1Password)
				if r.status != http.StatusOK || r.body["status"] != "authenticated" {
					t.Fatalf("%s: status = %d, step = %v", step, r.status, r.body["status"])
				}
			}
			after := readPassword(t, pool, id)
			if !strings.HasPrefix(after.hash, "pbkdf2_sha256$") {
				t.Error("the stored value is not pbkdf2_sha256")
			}
			if after.needs != before.needs || !after.changedAt.Equal(before.changedAt) {
				t.Error("the facts of the password change moved")
			}
		})
	}
	add("unknown", "md5$1$aa$bb")
	wantStatus(t, "an unknown form", login("unknown", v1Password), http.StatusUnauthorized)
}
