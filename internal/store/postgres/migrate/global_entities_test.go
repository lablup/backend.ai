package migrate_test

import (
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/lablup/backend.ai/internal/store/postgres/migrate"
	"github.com/lablup/backend.ai/migrations"
)

// globalGraph counts the rows 0005 owns: the singletons, their nodes and the self edges.
type globalGraph struct {
	singletons, nodes, owns, governs int
}

func globalGraphOf(t *testing.T, db *sql.DB) globalGraph {
	t.Helper()
	var g globalGraph
	err := db.QueryRowContext(t.Context(), `SELECT
		(SELECT count(*) FROM public.global_entities),
		(SELECT count(*) FROM public.virtual_entities WHERE entity_type = 'global'),
		(SELECT count(*) FROM public.entity_memberships em
			JOIN public.virtual_entities ve ON ve.id = em.virtual_entity_id AND ve.id = em.member_entity_id
			WHERE ve.entity_type = 'global' AND NOT em.capped),
		(SELECT count(*) FROM public.scope_bindings sb
			JOIN public.virtual_entities ve ON ve.id = sb.virtual_entity_id AND ve.id = sb.scope_entity_id
			WHERE ve.entity_type = 'global' AND sb.permission_cap IS NULL)`).
		Scan(&g.singletons, &g.nodes, &g.owns, &g.governs)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func upTo0004(t *testing.T) fs.FS {
	t.Helper()
	files := fstest.MapFS{}
	for _, name := range []string{"0001_initial_schema.sql", "0002_domain_lifecycle.sql", "0003_domain_drop_legacy_columns.sql", "0004_write_positions.sql"} {
		data, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return files
}

func TestGlobalEntitiesMigrationBuildsTheSingletons(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	want := globalGraph{singletons: 2, nodes: 2, owns: 2, governs: 2}
	if got := globalGraphOf(t, db); got != want {
		t.Fatalf("after Up: %+v, want %+v", got, want)
	}
	var names string
	err := db.QueryRowContext(ctx, `SELECT string_agg(name, ',' ORDER BY name) FROM public.global_entities`).Scan(&names)
	if err != nil {
		t.Fatal(err)
	}
	if names != "global,public" {
		t.Fatalf("names = %s, want global,public", names)
	}
}

func TestGlobalEntitiesMigrationChangesNothingOnAnExistingGraph(t *testing.T) {
	db := openEmpty(t)
	ctx := t.Context()
	if err := migrate.UpFS(ctx, db, upTo0004(t)); err != nil {
		t.Fatal(err)
	}
	// The graph alembic left: the rows and their nodes and edges, with ids of their own.
	seed := []string{
		`INSERT INTO public.global_entities (name) VALUES ('global'), ('public')`,
		`INSERT INTO public.virtual_entities (entity_type, entity_id) SELECT 'global', id FROM public.global_entities`,
		`INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
			SELECT id, id, FALSE FROM public.virtual_entities WHERE entity_type = 'global'`,
		`INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
			SELECT id, id, NULL FROM public.virtual_entities WHERE entity_type = 'global'`,
	}
	for _, q := range seed {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() string {
		var s string
		err := db.QueryRowContext(ctx, `SELECT string_agg(ge.id::text || ve.id::text, ',' ORDER BY ge.name)
			FROM public.global_entities ge JOIN public.virtual_entities ve ON ve.entity_id = ge.id`).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := ids()

	if err := migrate.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	want := globalGraph{singletons: 2, nodes: 2, owns: 2, governs: 2}
	if got := globalGraphOf(t, db); got != want {
		t.Fatalf("after Up: %+v, want %+v", got, want)
	}
	if after := ids(); after != before {
		t.Fatalf("ids changed: %s, was %s", after, before)
	}
}
