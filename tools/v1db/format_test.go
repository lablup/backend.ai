package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const (
	groupID   = "0192a1b2-0000-7000-8000-000000000001"
	sessionID = "0192a1b2-0000-7000-8000-000000000002"
	routeID   = "0192a1b2-0000-7000-8000-000000000003"
)

// formatDDL is small tables in the shape of the links the format follows: two rows that refer to
// each other, and a row two links away from a name.
const formatDDL = `
CREATE TABLE public.sessions (id uuid PRIMARY KEY, name text, replica_id uuid, created_at timestamptz,
    dotfiles bytea, config json, labels jsonb, hosts text[], note text, status_history jsonb);
CREATE TABLE public.routings (id uuid PRIMARY KEY, session uuid REFERENCES public.sessions (id));
ALTER TABLE public.sessions ADD FOREIGN KEY (replica_id) REFERENCES public.routings (id);
CREATE TABLE public.kernel_groups (id uuid PRIMARY KEY, session_id uuid REFERENCES public.sessions (id));
CREATE TABLE public.kernel_group_environ (kernel_group_id uuid REFERENCES public.kernel_groups (id), key text, value text);
`

func formatRows() []row {
	session := ref{table: "sessions", column: "id", key: values{"name": "train"}}
	group := ref{table: "kernel_groups", column: "id", key: values{"session_id": session}}
	typed := values{
		"created_at": ago(48 * time.Hour), "dotfiles": []byte{0x90}, "config": values{"a": 1},
		"labels": []any{"x", ago(time.Hour)}, "hosts": []string{"h1", "h2"},
		"status_history": values{
			"PENDING": ago(48 * time.Hour),
			"steps":   []values{{"at": ago(time.Hour)}},
		},
	}
	inserted := values{"id": sessionID, "name": "train"}
	for k, v := range typed {
		inserted[k] = v
	}
	return []row{
		{
			name: "session", table: "sessions", values: inserted, late: values{"replica_id": routeID},
			want: []want{{table: "sessions", key: values{"name": "train", "created_at": ago(48 * time.Hour)}, values: typed}},
		},
		{
			name: "route", table: "routings", values: values{"id": routeID, "session": sessionID},
			want: []want{{
				table: "sessions", key: values{"name": "train"},
				values: values{"replica_id": ref{table: "routings", column: "id", key: values{"session": session}}},
			}},
		},
		{
			name: "group", table: "kernel_groups", values: values{"id": groupID, "session_id": sessionID},
			want: []want{{table: "kernel_groups", key: values{"id": group}}},
		},
		{
			name: "environ", table: "kernel_group_environ",
			values: values{"kernel_group_id": groupID, "key": "LANG", "value": "C"},
			want: []want{{
				table: "kernel_group_environ", key: values{"kernel_group_id": group, "key": "LANG"},
				values: values{"value": "C"},
			}},
		},
	}
}

func loadRows(t *testing.T, pool *pgxpool.Pool, tg target) {
	t.Helper()
	conn, err := pgx.Connect(t.Context(), dbtest.URL(t, pool))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := load(t.Context(), conn, tg); err != nil {
		t.Fatal(err)
	}
}

func TestFormat(t *testing.T) {
	t.Parallel()
	pool := dbtest.NewEmpty(t)
	now := time.Now()
	rows := formatRows()
	loadRows(t, pool, target{schema: freshSchema, ddl: formatDDL, areas: []area{{name: "test", rows: rows}}, now: now})
	for _, r := range rows {
		if err := checkRow(t.Context(), pool, r, now); err != nil {
			t.Errorf("%s: %v", r.name, err)
		}
	}

	var same bool
	query := `SELECT (status_history->>'PENDING')::timestamptz = created_at
    AND (status_history#>>'{steps,0,at}')::timestamptz = (labels->>1)::timestamptz FROM public.sessions`
	if err := pool.QueryRow(t.Context(), query).Scan(&same); err != nil {
		t.Fatalf("read the times in JSON: %v", err)
	}
	if !same {
		t.Error("an ago in JSON is not the time it is in a column")
	}
	if _, err := json.Marshal(map[string]ago{"at": ago(time.Hour)}); err == nil {
		t.Error("an ago that at does not replace is written as JSON")
	}

	if _, err := json.Marshal(values{"id": ref{table: "sessions", column: "id"}}); err == nil {
		t.Error("a ref inside a JSON value is written as JSON")
	}

	secret := row{secrets: []string{"note"}, want: []want{{table: "sessions", key: values{"name": "train"}, values: values{"note": "made-up-secret"}}}}
	if err := checkRow(t.Context(), pool, secret, now); err == nil || strings.Contains(err.Error(), "made-up-secret") {
		t.Errorf("a wrong secret: %v, want an error without the value", err)
	}

	wants := func(w want) row { return row{want: []want{w}} }
	session := values{"name": "train"}
	for name, c := range map[string]struct {
		row  row
		now  time.Time
		want string
	}{
		"no want":      {row{}, now, "has no want"},
		"another time": {rows[0], now.Add(time.Hour), "0 rows of sessions"},
		"wrong bytes":  {wants(want{table: "sessions", key: session, values: values{"dotfiles": []byte{0x91}}}), now, "dotfiles ="},
		"wrong time":   {wants(want{table: "sessions", key: session, values: values{"created_at": ago(time.Hour)}}), now, "created_at ="},
		"wrong json":   {wants(want{table: "sessions", key: session, values: values{"config": values{"a": 2}}}), now, "config ="},
		"wrong time in JSON": {wants(want{table: "sessions", key: session, values: values{"status_history": values{
			"PENDING": ago(time.Hour), "steps": []values{{"at": ago(time.Hour)}},
		}}}), now, "status_history ="},
		"wrong table":   {wants(want{table: "kernel_group", key: session}), now, "find in kernel_group"},
		"wrong column":  {wants(want{table: "sessions", key: session, values: values{"nmae": "train"}}), now, "nmae"},
		"ref column":    {wants(want{table: "sessions", key: values{"id": ref{table: "routings", column: "sesion", key: values{"id": routeID}}}}), now, "sesion"},
		"ref of none":   {wants(want{table: "sessions", key: values{"id": ref{table: "routings", column: "session", key: values{"id": sessionID}}}}), now, "0 rows of routings"},
		"ref of NULL":   {wants(want{table: "sessions", key: values{"id": ref{table: "sessions", column: "note", key: session}}}), now, "is NULL"},
		"row not there": {wants(want{table: "sessions", key: values{"name": "none"}}), now, "0 rows of sessions"},
	} {
		err := checkRow(t.Context(), pool, c.row, c.now)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error with %q", name, err, c.want)
		}
	}
}

// TestMigrateFollowsTheSlotsOfADomain adds a domain with slots that takes the first name of the
// policies of domains, so a want that depends on that name reads another policy.
func TestMigrateFollowsTheSlotsOfADomain(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	pool := dbtest.NewEmpty(t)
	ddl, err := readSchema(schemaDir(), freshSchema)
	if err != nil {
		t.Fatal(err)
	}
	fewer := domainWithSlots("fewer-slots", values{"cpu": "1", "mem": "1g"}, 1, 1<<30)
	tg := target{schema: freshSchema, ddl: ddl, areas: append(areas(), area{name: "test", rows: []row{fewer}}), now: time.Now()}
	loadRows(t, pool, tg)
	db := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrate.UpFS(ctx, db, mustAfter0001(t)); err != nil {
		t.Fatal(err)
	}

	checkQuery(t, pool, "fewer-slots", `SELECT d.name FROM public.domains d
JOIN public.resource_policies p ON p.id = d.resource_policy_id WHERE p.name = 'domain-1'`)
	for _, a := range tg.areas {
		for _, r := range a.rows {
			if err := checkRow(ctx, pool, r, tg.now); err != nil {
				t.Errorf("%s: %s: %v", a.name, r.name, err)
			}
		}
	}
	wrong := domainWithSlots("with-slots", values{}, 8, 16)
	err = checkRow(ctx, pool, wrong, tg.now)
	if err == nil || !strings.Contains(err.Error(), "resource_policy_slots.quantity = 17179869184.000000, want 16") {
		t.Errorf("a wrong quantity: %v", err)
	}
	swapped := domainWithSlots("fewer-slots", values{}, 8, 16<<30)
	if err := checkRow(ctx, pool, swapped, tg.now); err == nil {
		t.Error("the quantities of another domain are accepted")
	}
}
