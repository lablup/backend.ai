package migrate_test

import (
	"database/sql"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// insertLegacyDomain is an insert into the schema of 0001.
const insertLegacyDomain = `INSERT INTO public.domains (name, is_active, total_resource_slots, allowed_vfolder_hosts, allowed_docker_registries, dotfiles)
	VALUES ($1, $2, '{}', '{}', '{}', ''::bytea)`

// insertDomain is an insert into the schema after 0003: the columns without a default.
const insertDomain = `INSERT INTO public.domains (name) VALUES ($1)`

type lifecycle struct {
	desired   sql.NullString
	state     string
	deletedAt sql.NullTime
}

func lifecycleOf(t *testing.T, db *sql.DB, name string) lifecycle {
	t.Helper()
	var l lifecycle
	err := db.QueryRowContext(t.Context(), `SELECT desired_state, state, deleted_at FROM public.domains WHERE name = $1`, name).
		Scan(&l.desired, &l.state, &l.deletedAt)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func firstOnly(t *testing.T) fs.FS {
	t.Helper()
	first, err := fs.ReadFile(migrations.Files, "0001_initial_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	return fstest.MapFS{"0001_initial_schema.sql": {Data: first}}
}

// A domain that was inactive before the migration is deleted afterwards, with the time of
// the migration as its deleted_at; an active one is ready.
func TestDomainLifecycleBackfillsTheExistingRows(t *testing.T) {
	t.Parallel()
	db := openFrom(t, firstOnly(t))
	ctx := t.Context()
	for name, active := range map[string]bool{"live": true, "retired": false} {
		if _, err := db.ExecContext(ctx, insertLegacyDomain, name, active); err != nil {
			t.Fatal(err)
		}
	}

	start := time.Now().Add(-time.Minute)
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	if got := lifecycleOf(t, db, "live"); got.desired.Valid || got.state != "ready" || got.deletedAt.Valid {
		t.Errorf("active domain = %+v, want ready, no request and no deleted_at", got)
	}
	got := lifecycleOf(t, db, "retired")
	if got.desired.Valid || got.state != "deleted" || !got.deletedAt.Valid || got.deletedAt.Time.Before(start) {
		t.Errorf("inactive domain = %+v, want deleted, no request and the time of the migration", got)
	}
	// The defaults only filled the existing rows: a new row names its state.
	if _, err := db.ExecContext(ctx, insertDomain, "new"); err == nil {
		t.Error("a row without state was accepted")
	}
}

func TestDomainLifecycleConstraints(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	n := 0
	insert := func(desired any, state string, deletedAt any) error {
		n++
		_, err := db.ExecContext(ctx, `INSERT INTO public.domains
			(name, desired_state, state, deleted_at) VALUES ($1, $2, $3, $4)`, fmt.Sprintf("d%d", n), desired, state, deletedAt)
		return err
	}
	now := time.Now()
	cases := []struct {
		name      string
		desired   any
		state     string
		deletedAt any
		code      string // the violated constraint, or "" for none
	}{
		{"ready", nil, "ready", nil, ""},
		{"deleted", nil, "deleted", now, ""},
		{"purge requested", "purged", "deleted", now, ""},
		{"purging", "purged", "purging", now, ""},
		{"purging without a request", nil, "purging", now, ""},
		{"ready is not a desired state", "ready", "ready", nil, "ck_domains_desired_state"},
		{"deleted is not a desired state", "deleted", "deleted", now, "ck_domains_desired_state"},
		{"unknown state", nil, "purged", now, "ck_domains_state"},
		{"ready with deleted_at", nil, "ready", now, "ck_domains_deleted_at"},
		{"deleted without deleted_at", nil, "deleted", nil, "ck_domains_deleted_at"},
		{"purging without deleted_at", "purged", "purging", nil, "ck_domains_deleted_at"},
		{"purge requested on a ready domain", "purged", "ready", nil, "ck_domains_purge_request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := insert(c.desired, c.state, c.deletedAt)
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

// 0006 reads a domain of the earlier model (the request in desired_state, the worker
// following in state) as the model of the API changing state.
func TestDomainStateRequestsConvertTheExistingRows(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	before := fstest.MapFS{}
	entries, err := fs.ReadDir(migrations.Files, ".")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sql") && e.Name() < "0006" {
			data, err := fs.ReadFile(migrations.Files, e.Name())
			if err != nil {
				t.Fatal(err)
			}
			before[e.Name()] = &fstest.MapFile{Data: data}
		}
	}
	if err := migrate.UpFS(ctx, db, before); err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		name, desired, state string
		deletedAt            any
	}{
		{"kept", "ready", "ready", nil},
		{"deleting", "deleted", "ready", time.Now()},
		{"deleted", "deleted", "deleted", time.Now()},
		{"restoring", "ready", "deleted", nil},
		{"purge-waiting", "purged", "ready", time.Now()},
		{"purge-requested", "purged", "deleted", time.Now()},
		{"purging", "purged", "purging", time.Now()},
	}
	for _, r := range rows {
		_, err := db.ExecContext(ctx, `INSERT INTO public.domains (name, desired_state, state, deleted_at) VALUES ($1, $2, $3, $4)`,
			r.name, r.desired, r.state, r.deletedAt)
		if err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
	}
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		desired, state string // an empty desired is NULL
		deleted        bool
	}{
		"kept":            {"", "ready", false},
		"deleting":        {"", "deleted", true},
		"deleted":         {"", "deleted", true},
		"restoring":       {"", "ready", false},
		"purge-waiting":   {"purged", "deleted", true},
		"purge-requested": {"purged", "deleted", true},
		"purging":         {"purged", "purging", true},
	}
	for name, w := range want {
		got := lifecycleOf(t, db, name)
		if got.desired.String != w.desired || got.desired.Valid != (w.desired != "") || got.state != w.state || got.deletedAt.Valid != w.deleted {
			t.Errorf("%s = %+v, want desired %q, state %s, deleted_at set %v", name, got, w.desired, w.state, w.deleted)
		}
	}
	if n := count(t, db, `SELECT count(*) FROM pg_catalog.pg_indexes WHERE tablename = 'domains' AND indexname = 'ix_domains_desired_state'
		AND indexdef LIKE '%WHERE (desired_state IS NOT NULL)'`); n != 1 {
		t.Errorf("the partial index of the requests is missing")
	}
}

// 0003 drops the legacy columns and gives the two required columns a default.
func TestDomainDropsTheLegacyColumns(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, c := range []string{"dotfiles", "allowed_docker_registries", "is_active", "status"} {
		if n := count(t, db, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = 'domains' AND column_name = '`+c+`'`); n != 0 {
			t.Errorf("column %s is still in domains", c)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO public.domains (name, state) VALUES ('d', 'ready')`); err != nil {
		t.Fatal(err)
	}
	var slots, hosts string
	if err := db.QueryRowContext(ctx, `SELECT total_resource_slots::text, allowed_vfolder_hosts::text FROM public.domains WHERE name = 'd'`).
		Scan(&slots, &hosts); err != nil {
		t.Fatal(err)
	}
	if slots != "{}" || hosts != "{}" {
		t.Errorf("defaults = %s, %s, want {} and {}", slots, hosts)
	}
}

const insertHistory = `INSERT INTO public.transition_history (created_at, target_type, target_id, category, to_state, result, actor_type)
	VALUES ($1, 'domain', public.uuid_generate_v7(), $2, 'deleted', 'success', 'worker')`

func TestTransitionHistoryIsPartitionedByMonth(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, `SELECT count(*) FROM pg_catalog.pg_inherits i JOIN pg_catalog.pg_class c ON c.oid = i.inhparent
		WHERE c.relname = 'transition_history'`); n != 36 {
		t.Errorf("partitions = %d, want 36 (2026-01 to 2028-12)", n)
	}

	cases := []struct {
		name      string
		at        string
		partition string // "" for a row no partition takes
	}{
		{"the first month", "2026-01-01 00:00:00+00", "transition_history_2026_01"},
		{"the end of a month", "2026-12-31 23:59:59.999999+00", "transition_history_2026_12"},
		{"the start of the next month", "2027-01-01 00:00:00+00", "transition_history_2027_01"},
		{"the last month", "2028-12-31 23:59:59+00", "transition_history_2028_12"},
		{"a leap day", "2028-02-29 12:00:00+00", "transition_history_2028_02"},
		{"before the first month", "2025-12-31 23:59:59+00", ""},
		{"after the last month", "2029-01-01 00:00:00+00", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var relname string
			err := db.QueryRowContext(ctx, `WITH r AS (`+insertHistory+` RETURNING tableoid::regclass::text AS t)
				SELECT t FROM r`, c.at, "desired_state").Scan(&relname)
			if c.partition == "" {
				if err == nil || !strings.Contains(err.Error(), "no partition") {
					t.Fatalf("err = %v, want no partition of the relation", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if relname != "public."+c.partition {
				t.Errorf("row went to %s, want %s", relname, c.partition)
			}
		})
	}
}

func TestTransitionHistoryColumns(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	var version int
	var attempts int
	var createdEqualsUpdated bool
	err := db.QueryRowContext(ctx, `INSERT INTO public.transition_history (target_type, target_id, category, to_state, result, actor_type)
		VALUES ('domain', public.uuid_generate_v7(), 'state', 'ready', 'success', 'worker')
		RETURNING (get_byte(uuid_send(id), 6) >> 4), attempts, created_at = updated_at`).Scan(&version, &attempts, &createdEqualsUpdated)
	if err != nil {
		t.Fatal(err)
	}
	if version != 7 || attempts != 1 || !createdEqualsUpdated {
		t.Errorf("id version %d, attempts %d, created_at = updated_at %v", version, attempts, createdEqualsUpdated)
	}

	bad := map[string]string{
		"unknown category":   `INSERT INTO public.transition_history (target_type, target_id, category, to_state, result, actor_type) VALUES ('d', public.uuid_generate_v7(), 'other', 'x', 'success', 'worker')`,
		"unknown actor type": `INSERT INTO public.transition_history (target_type, target_id, category, to_state, result, actor_type) VALUES ('d', public.uuid_generate_v7(), 'desired_state', 'x', 'success', 'robot')`,
		"unknown result":     `INSERT INTO public.transition_history (target_type, target_id, category, to_state, result, actor_type) VALUES ('d', public.uuid_generate_v7(), 'desired_state', 'x', 'maybe', 'worker')`,
		"zero attempts":      `INSERT INTO public.transition_history (target_type, target_id, category, to_state, result, attempts, actor_type) VALUES ('d', public.uuid_generate_v7(), 'desired_state', 'x', 'success', 0, 'worker')`,
		"no target":          `INSERT INTO public.transition_history (target_type, category, to_state, result, actor_type) VALUES ('d', 'desired_state', 'x', 'success', 'worker')`,
	}
	for name, q := range bad {
		if _, err := db.ExecContext(ctx, q); err == nil {
			t.Errorf("%s: the row was accepted", name)
		}
	}

	// A history of a target is read with the index of the target and the time.
	var def string
	err = db.QueryRowContext(ctx, `SELECT pg_get_indexdef(indexrelid) FROM pg_catalog.pg_index
		WHERE indrelid = 'public.transition_history'::regclass AND NOT indisprimary`).Scan(&def)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(def, "(target_id, created_at DESC, id DESC)") {
		t.Errorf("index = %s", def)
	}
}

// The migration has no Down section (migrations/AGENTS.md). What it adds is removed by
// the statements below, in a transaction that is rolled back here.
func TestDomainLifecycleCanBeReverted(t *testing.T) {
	t.Parallel()
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []string{
		`DROP TABLE public.transition_history`,
		`DROP INDEX public.ix_domains_created_at`,
		`DROP INDEX public.ix_domains_updated_at`,
		`DROP INDEX public.ix_domains_desired_state`,
		`ALTER TABLE public.domains DROP COLUMN desired_state, DROP COLUMN state, DROP COLUMN deleted_at`,
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'domains' AND column_name IN ('desired_state', 'state', 'deleted_at')`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("columns left = %d", n)
	}
}
