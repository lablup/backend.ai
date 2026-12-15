package workeruser_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	workeruser "github.com/lablup/backend.ai/internal/store/worker/user"
)

func TestPurgeDeletesAUserThatHasAKeypair(t *testing.T) {
	pool := dbtest.New(t)
	s, err := workeruser.New(pool)
	if err != nil {
		t.Fatal(err)
	}
	ctx := requestctx.WithActor(t.Context(), requestctx.WorkerActor())
	name := "u" + tail()
	var id uuid.UUID
	err = pool.QueryRow(ctx, `WITH d AS (INSERT INTO domains (name) VALUES ($1::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id, state, desired_state)
		SELECT $1::text, $1::text||'@example.com', d.id, 'user', $1::text, false,
			(SELECT id FROM resource_policies WHERE is_user_default), (SELECT id FROM storage_policies WHERE is_user_default), 'purging', 'purged'
		FROM d RETURNING id`, name).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO keypairs (access_key, secret_key, is_active, "user", resource_policy) VALUES ($1, 'secret', true, $2, 'default')`, "AK"+name, id); err != nil {
		t.Fatal(err)
	}
	res, err := s.Purge(ctx, []entity.UserID{entity.NewID[entity.UserKind](id)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Purged) != 1 {
		t.Fatalf("purged = %v, with children = %v", res.Purged, res.WithChildren)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM keypairs WHERE "user" = $1`, id).Scan(&n); err != nil || n != 0 {
		t.Fatalf("keypairs left = %d, %v", n, err)
	}
}

func tail() string {
	s := uuid.Must(uuid.NewV7()).String()
	return s[len(s)-8:]
}
