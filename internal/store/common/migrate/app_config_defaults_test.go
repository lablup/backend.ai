package migrate_test

import (
	"database/sql"
	"io/fs"
	"testing"

	"github.com/lablup/backend.ai/migrations"
)

const appConfigDefaultsStep = "app_config_defaults"

// scopesOf lists the global scopes (by singleton name) that own and govern the node of the entity.
func scopesOf(t *testing.T, db *sql.DB, entityType, selector string) (own, govern string) {
	t.Helper()
	q := func(table, entityCol, scopeCol string) string {
		return `SELECT coalesce(string_agg(DISTINCT ge.name, ',' ORDER BY ge.name), '') FROM public.` + table + ` x
			JOIN public.virtual_entities ve ON ve.id = x.` + entityCol + `
			JOIN public.virtual_entities sc ON sc.id = x.` + scopeCol + ` AND sc.entity_type = 'global'
			JOIN public.global_entities ge ON ge.id = sc.entity_id
			WHERE ve.entity_type = '` + entityType + `' AND ve.entity_id = (` + selector + `)`
	}
	return queryText(t, db, q("entity_memberships", "member_entity_id", "virtual_entity_id")), queryText(t, db, q("scope_bindings", "virtual_entity_id", "scope_entity_id"))
}

func selfEdges(t *testing.T, db *sql.DB, entityType, selector string) (own, govern string) {
	t.Helper()
	own = queryText(t, db, `SELECT count(*)::text FROM public.entity_memberships em JOIN public.virtual_entities ve ON ve.id = em.virtual_entity_id
		WHERE em.virtual_entity_id = em.member_entity_id AND ve.entity_type = '`+entityType+`' AND ve.entity_id = (`+selector+`)`)
	govern = queryText(t, db, `SELECT count(*)::text FROM public.scope_bindings sb JOIN public.virtual_entities ve ON ve.id = sb.virtual_entity_id
		WHERE sb.virtual_entity_id = sb.scope_entity_id AND ve.entity_type = '`+entityType+`' AND ve.entity_id = (`+selector+`)`)
	return own, govern
}

func TestAppConfigDefaultsMigrationInstallsTheDefinitionsAndSlotTypes(t *testing.T) {
	t.Parallel()
	db := openThrough(t, appConfigDefaultsStep)

	wantText(t, db, "domainConfig,publicConfigByDomain,userConfig", `SELECT string_agg(name, ',' ORDER BY name) FROM public.app_config_definitions`)
	wantText(t, db, "cpu:count:true:false:100,mem:bytes:true:true:200", `SELECT string_agg(slot_name || ':' || slot_type || ':' || required || ':' || number_format_binary || ':' || rank, ',' ORDER BY rank)
		FROM public.resource_slot_types WHERE slot_name IN ('cpu', 'mem')`)
	wantText(t, db, "eff6619c-a85c-40f4-ae59-608b0f683b4f,9d1a589e-2a78-491e-97d0-32d2a0079564", `SELECT string_agg(id::text, ',' ORDER BY rank) FROM public.resource_slot_types WHERE slot_name IN ('cpu', 'mem')`)

	for _, name := range []string{"userConfig", "domainConfig", "publicConfigByDomain"} {
		sel := `SELECT id FROM public.app_config_definitions WHERE name = '` + name + `'`
		own, govern := selfEdges(t, db, "app_config_definition", sel)
		if own != "1" || govern != "1" {
			t.Errorf("%s: self own %s, self govern %s, want 1 and 1", name, own, govern)
		}
		own, govern = scopesOf(t, db, "app_config_definition", sel)
		if own != "global" || govern != "global" {
			t.Errorf("%s: owned by %q, governed by %q, want global and global", name, own, govern)
		}
	}
	for _, name := range []string{"cpu", "mem"} {
		sel := `SELECT id FROM public.resource_slot_types WHERE slot_name = '` + name + `'`
		own, govern := selfEdges(t, db, "resource_slot_type", sel)
		if own != "1" || govern != "1" {
			t.Errorf("%s: self own %s, self govern %s, want 1 and 1", name, own, govern)
		}
		own, govern = scopesOf(t, db, "resource_slot_type", sel)
		if own != "global,public" || govern != "global,public" {
			t.Errorf("%s: owned by %q, governed by %q, want global,public and global,public", name, own, govern)
		}
	}
}

// A row that exists keeps its values and gets the node and edges it lacks.
func TestAppConfigDefaultsMigrationKeepsTheRowsThatExist(t *testing.T) {
	t.Parallel()
	db := openBefore(t, appConfigDefaultsStep)
	mustExec(t, db, `INSERT INTO public.app_config_definitions (name) VALUES ('userConfig')`)
	mustExec(t, db, `INSERT INTO public.resource_slot_types (slot_name, slot_type, display_name, rank) VALUES ('mem', 'bytes', 'Memory', 5)`)
	idOf := func(table, col, name string) string {
		return queryText(t, db, `SELECT id::text FROM public.`+table+` WHERE `+col+` = '`+name+`'`)
	}
	definition, slot := idOf("app_config_definitions", "name", "userConfig"), idOf("resource_slot_types", "slot_name", "mem")

	mustUpThrough(t, db, appConfigDefaultsStep)

	wantText(t, db, definition, `SELECT id::text FROM public.app_config_definitions WHERE name = 'userConfig'`)
	wantText(t, db, "3", `SELECT count(*)::text FROM public.app_config_definitions`)
	wantText(t, db, slot+":Memory:5:false", `SELECT id || ':' || display_name || ':' || rank || ':' || number_format_binary FROM public.resource_slot_types WHERE slot_name = 'mem'`)
	wantText(t, db, "2", `SELECT count(*)::text FROM public.resource_slot_types WHERE slot_name IN ('cpu', 'mem')`)
	if own, govern := selfEdges(t, db, "app_config_definition", `SELECT id FROM public.app_config_definitions WHERE name = 'userConfig'`); own != "1" || govern != "1" {
		t.Errorf("userConfig: self own %s, self govern %s, want 1 and 1", own, govern)
	}
	if own, govern := scopesOf(t, db, "resource_slot_type", `SELECT id FROM public.resource_slot_types WHERE slot_name = 'mem'`); own != "global,public" || govern != "global,public" {
		t.Errorf("mem: owned by %q, governed by %q", own, govern)
	}
}

// The statements insert nothing the second time: the rows of the three definitions and two slot
// types and their edges stay as many as they were.
func TestAppConfigDefaultsStatementsAreIdempotent(t *testing.T) {
	t.Parallel()
	db := openThrough(t, appConfigDefaultsStep)
	count := func() string {
		return queryText(t, db, `SELECT (SELECT count(*) FROM public.app_config_definitions) || ',' || (SELECT count(*) FROM public.resource_slot_types)
			|| ',' || (SELECT count(*) FROM public.virtual_entities) || ',' || (SELECT count(*) FROM public.entity_memberships) || ',' || (SELECT count(*) FROM public.scope_bindings)`)
	}
	before := count()
	body, err := fs.ReadFile(migrations.Files, "0072_app_config_defaults.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(t.Context(), string(body)); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if after := count(); after != before {
		t.Fatalf("after the second run %s, before %s", after, before)
	}
}
