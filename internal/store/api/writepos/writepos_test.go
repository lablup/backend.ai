package writepos_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func newUser(t *testing.T, pool *pgxpool.Pool, name string) entity.UserID {
	t.Helper()
	ctx := t.Context()
	var domainID uuid.UUID
	err := pool.QueryRow(ctx, `INSERT INTO domains (name, state) VALUES ('d-'||$1::text, 'ready') RETURNING id`, name).Scan(&domainID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO user_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_session_count_per_model_session, max_customized_image_count)
		VALUES ('p-'||$1::text, 0, 0, 0, 0)`, name); err != nil {
		t.Fatal(err)
	}
	var id uuid.UUID
	err = pool.QueryRow(ctx, `WITH rp AS (INSERT INTO resource_policies (name, default_for_unspecified) VALUES (gen_random_uuid()::text, 'UNLIMITED') RETURNING id),
		sp AS (INSERT INTO storage_policies (name) VALUES (gen_random_uuid()::text) RETURNING id)
		INSERT INTO users (username, email, domain_id, role, resource_policy, sudo_session_enabled, resource_policy_id, storage_policy_id)
		SELECT $1::text, $1::text||'@example.com', $2, 'user', 'p-'||$1::text, false, rp.id, sp.id FROM rp, sp RETURNING id`, name, domainID).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.UserKind](id)
}

func readPositions(t *testing.T, pool *pgxpool.Pool, user entity.UserID) db.Positions {
	t.Helper()
	var userLSN, permissionLSN string
	err := pool.QueryRow(t.Context(), `SELECT COALESCE(u.lsn, '0/0'::pg_lsn)::text, p.lsn::text FROM permission_write_position p
		LEFT JOIN user_write_positions u ON u.user_id = $1 WHERE p.id`, user).Scan(&userLSN, &permissionLSN)
	if err != nil {
		t.Fatal(err)
	}
	u, err := db.ParseLSN(userLSN)
	if err != nil {
		t.Fatal(err)
	}
	p, err := db.ParseLSN(permissionLSN)
	if err != nil {
		t.Fatal(err)
	}
	return db.Positions{User: u, Permission: p}
}

func TestRecordUserWritesOnlyAGreaterPosition(t *testing.T) {
	pool := dbtest.New(t)
	w := writepos.New()
	user := newUser(t, pool, "alice")
	ctx := t.Context()

	steps := []struct {
		name string
		lsn  db.LSN
		want db.LSN
	}{
		{"first record inserts", 100, 100},
		{"greater replaces", 200, 200},
		{"smaller is ignored", 150, 200},
		{"equal is ignored", 200, 200},
		{"greater again", 300, 300},
	}
	for _, s := range steps {
		if err := w.RecordUser(ctx, pool, user, s.lsn); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		got := readPositions(t, pool, user)
		if got.User != s.want {
			t.Errorf("%s: user position = %d, want %d", s.name, got.User, s.want)
		}
	}
}

func TestRecordPermissionWritesOnlyAGreaterPosition(t *testing.T) {
	pool := dbtest.New(t)
	w := writepos.New()
	user := newUser(t, pool, "alice")
	ctx := t.Context()

	steps := []struct {
		name string
		lsn  db.LSN
		want db.LSN
	}{
		{"greater than the seed", 100, 100},
		{"smaller is ignored", 50, 100},
		{"equal is ignored", 100, 100},
		{"greater replaces", 400, 400},
	}
	for _, s := range steps {
		if err := w.RecordPermission(ctx, pool, s.lsn); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		got := readPositions(t, pool, user)
		if got.Permission != s.want {
			t.Errorf("%s: permission position = %d, want %d", s.name, got.Permission, s.want)
		}
	}
}

func TestPositionsPerUser(t *testing.T) {
	pool := dbtest.New(t)
	w := writepos.New()
	alice := newUser(t, pool, "alice")
	bob := newUser(t, pool, "bob")
	ctx := t.Context()

	if got := readPositions(t, pool, alice); got != (db.Positions{}) {
		t.Errorf("positions of a user without a row = %+v, want both 0", got)
	}

	if err := w.RecordUser(ctx, pool, alice, 111); err != nil {
		t.Fatal(err)
	}
	if err := w.RecordUser(ctx, pool, bob, 222); err != nil {
		t.Fatal(err)
	}
	if err := w.RecordPermission(ctx, pool, 333); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[entity.UserID]db.Positions{
		alice: {User: 111, Permission: 333},
		bob:   {User: 222, Permission: 333},
	} {
		got := readPositions(t, pool, user)
		if got != want {
			t.Errorf("positions of %s = %+v, want %+v", user, got, want)
		}
	}
}

func TestRecordRecordsTheCurrentPosition(t *testing.T) {
	pool := dbtest.New(t)
	w := writepos.New()
	user := newUser(t, pool, "alice")
	ctx := t.Context()

	before, err := w.Current(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `CREATE TABLE touch (id int)`); err != nil {
		t.Fatal(err)
	}

	w.Record(ctx, pool, writepos.Written{User: user})
	got := readPositions(t, pool, user)
	if got.User <= before {
		t.Errorf("user position = %s, want a position after %s", got.User, before)
	}
	if got.Permission != 0 {
		t.Errorf("permission position = %s, want 0 for a write that is not a permission change", got.Permission)
	}

	w.Record(ctx, pool, writepos.Written{Permission: true})
	got = readPositions(t, pool, user)
	if got.Permission < before {
		t.Errorf("permission position = %s, want at least %s", got.Permission, before)
	}
}

func TestRecordFailureDoesNotPanic(t *testing.T) {
	pool := dbtest.New(t)
	w := writepos.New()
	missing := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	w.Record(t.Context(), pool, writepos.Written{User: missing, Permission: true})
	w.Record(t.Context(), pool, writepos.Written{})

	defer pool.Close()
	w.Record(t.Context(), pool, writepos.Written{User: missing})
}

func TestUserPositionIsRemovedWithTheUser(t *testing.T) {
	pool := dbtest.New(t)
	w := writepos.New()
	user := newUser(t, pool, "alice")
	ctx := t.Context()
	if err := w.RecordUser(ctx, pool, user, 10); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_write_positions WHERE user_id = $1`, user).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("rows after the user is deleted = %d, want 0", n)
	}
}

func TestReadReturnsTheUserAndThePermissionPosition(t *testing.T) {
	pool := dbtest.New(t)
	w := writepos.New()
	alice := newUser(t, pool, "alice")
	bob := newUser(t, pool, "bob")
	ctx := t.Context()

	got, err := w.Read(ctx, pool, alice)
	if err != nil {
		t.Fatal(err)
	}
	if got != (requestctx.WritePositions{}) {
		t.Errorf("positions of a user without a row = %+v, want both 0", got)
	}

	if err := w.RecordUser(ctx, pool, alice, 111); err != nil {
		t.Fatal(err)
	}
	if err := w.RecordPermission(ctx, pool, 333); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[entity.UserID]requestctx.WritePositions{
		alice: {User: 111, Permission: 333},
		bob:   {User: 0, Permission: 333},
	} {
		got, err := w.Read(ctx, pool, user)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("positions of %s = %+v, want %+v", user, got, want)
		}
	}
}
