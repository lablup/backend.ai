package migrate_test

import (
	"database/sql"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

func before(t *testing.T, version string) fs.FS {
	t.Helper()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") && e.Name() < version {
			data, err := fs.ReadFile(migrations.Files, e.Name())
			if err != nil {
				t.Fatal(err)
			}
			before[e.Name()] = &fstest.MapFile{Data: data}
		}
	}
	return before
}

const insertOldRegistry = `INSERT INTO public.container_registries (url, registry_name, ssl_verify)
	VALUES ($1, $2, $3) RETURNING id`

const insertOldImage = `INSERT INTO public.images
	(name, image, registry, registry_id, architecture, config_digest, size_bytes, type, labels, resources, status)
	VALUES ($1, 'img', 'reg', $2, 'x86_64', 'sha256:x', 1, 'COMPUTE', '{}', '{}', $3)`

// The image status ALIVE becomes state ready and DELETED becomes deleted with deleted_at.
func TestImageStatusMovesToState(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, before(t, "0011")); err != nil {
		t.Fatal(err)
	}
	var reg string
	if err := db.QueryRowContext(ctx, insertOldRegistry, "https://r", "r", nil).Scan(&reg); err != nil {
		t.Fatal(err)
	}
	for name, status := range map[string]string{"alive": "ALIVE", "gone": "DELETED"} {
		if _, err := db.ExecContext(ctx, insertOldImage, name, reg, status); err != nil {
			t.Fatal(err)
		}
	}
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		state   string
		deleted bool
	}{"alive": {"ready", false}, "gone": {"deleted", true}}
	for name, w := range want {
		var state string
		var desired sql.NullString
		var deletedAt sql.NullTime
		err := db.QueryRowContext(ctx, `SELECT state, desired_state, deleted_at FROM public.images WHERE name = $1`, name).
			Scan(&state, &desired, &deletedAt)
		if err != nil {
			t.Fatal(err)
		}
		if state != w.state || desired.Valid || deletedAt.Valid != w.deleted {
			t.Errorf("%s: state %s, desired %v, deleted_at set %v", name, state, desired, deletedAt.Valid)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'images' AND column_name = 'status'`); n != 0 {
		t.Error("images.status is still there")
	}
}

// A registry gets state ready, a time, and a NULL ssl_verify becomes true.
func TestRegistryGetsTheLifecycleColumns(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, before(t, "0011")); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := db.QueryRowContext(ctx, insertOldRegistry, "https://r", "r", nil).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	var state string
	var desired sql.NullString
	var ssl, timed bool
	err := db.QueryRowContext(ctx, `SELECT state, desired_state, ssl_verify, created_at IS NOT NULL AND updated_at IS NOT NULL
		FROM public.container_registries WHERE id = $1`, id).Scan(&state, &desired, &ssl, &timed)
	if err != nil {
		t.Fatal(err)
	}
	if state != "ready" || desired.Valid || !ssl || !timed {
		t.Errorf("state %s, desired %v, ssl_verify %v, times %v", state, desired, ssl, timed)
	}
}

func TestRegistryAndImageConstraints(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	reg := func(desired any, state string) error {
		_, err := db.ExecContext(ctx, `INSERT INTO public.container_registries (url, registry_name, type, desired_state, state)
			VALUES ('u', public.uuid_generate_v7()::text, 'docker', $1, $2)`, desired, state)
		return err
	}
	var regID string
	if err := db.QueryRowContext(ctx, `INSERT INTO public.container_registries (url, registry_name, type, state)
		VALUES ('u', 'base', 'docker', 'ready') RETURNING id`).Scan(&regID); err != nil {
		t.Fatal(err)
	}
	img := func(desired any, state string, deleted any) error {
		_, err := db.ExecContext(ctx, `INSERT INTO public.images
			(name, image, registry, registry_id, architecture, config_digest, size_bytes, type, labels, resources, desired_state, state, deleted_at)
			VALUES (public.uuid_generate_v7()::text, 'i', 'r', $1, 'a', 'd', 1, 'COMPUTE', '{}', '{}', $2, $3, $4)`,
			regID, desired, state, deleted)
		return err
	}
	cases := []struct {
		name string
		run  func() error
		code string
	}{
		{"registry ready", func() error { return reg(nil, "ready") }, ""},
		{"registry purge requested", func() error { return reg("purged", "ready") }, ""},
		{"registry purging", func() error { return reg("purged", "purging") }, ""},
		{"registry deleted is no state", func() error { return reg(nil, "deleted") }, "ck_container_registries_state"},
		{"registry ready is no desired state", func() error { return reg("ready", "ready") }, "ck_container_registries_desired_state"},
		{"registry purging without a request", func() error { return reg(nil, "purging") }, "ck_container_registries_purge_request"},
		{"image ready", func() error { return img(nil, "ready", nil) }, ""},
		{"image deleted", func() error { return img(nil, "deleted", time.Now()) }, ""},
		{"image purge requested", func() error { return img("purged", "deleted", time.Now()) }, ""},
		{"image ready with deleted_at", func() error { return img(nil, "ready", time.Now()) }, "ck_images_deleted_at"},
		{"image deleted without deleted_at", func() error { return img(nil, "deleted", nil) }, "ck_images_deleted_at"},
		{"image purge on a ready image", func() error { return img("purged", "ready", nil) }, "ck_images_purge_request"},
		{"image unknown state", func() error { return img(nil, "alive", time.Now()) }, "ck_images_state"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.run()
			if c.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.code) {
				t.Fatalf("err = %v, want a violation of %s", err, c.code)
			}
		})
	}
}
