package migrate_test

import (
	"database/sql"
	"io/fs"
	"os"
	"strconv"
	"testing"

	"go.yaml.in/yaml/v3"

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

func TestMigration0073AppConfigDefaultsMigrationInstallsTheDefinitionsAndSlotTypes(t *testing.T) {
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
func TestMigration0073AppConfigDefaultsMigrationKeepsTheRowsThatExist(t *testing.T) {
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
func TestMigration0073AppConfigDefaultsStatementsAreIdempotent(t *testing.T) {
	t.Parallel()
	db := openThrough(t, appConfigDefaultsStep)
	count := func() string {
		return queryText(t, db, `SELECT (SELECT count(*) FROM public.app_config_definitions) || ',' || (SELECT count(*) FROM public.resource_slot_types)
			|| ',' || (SELECT count(*) FROM public.virtual_entities) || ',' || (SELECT count(*) FROM public.entity_memberships) || ',' || (SELECT count(*) FROM public.scope_bindings)`)
	}
	before := count()
	body, err := fs.ReadFile(migrations.Files, "0073_app_config_defaults.sql")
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

type slotTypeSeedFile struct {
	Items []struct {
		UUID         string `yaml:"uuid"`
		SlotName     string `yaml:"slot_name"`
		SlotType     string `yaml:"slot_type"`
		Required     bool   `yaml:"required"`
		DisplayName  string `yaml:"display_name"`
		Description  string `yaml:"description"`
		DisplayUnit  string `yaml:"display_unit"`
		DisplayIcon  string `yaml:"display_icon"`
		NumberFormat struct {
			Binary      bool `yaml:"binary"`
			RoundLength int  `yaml:"round_length"`
		} `yaml:"number_format"`
		Rank int `yaml:"rank"`
	} `yaml:"items"`
}

// The cpu and mem rows of 0073 equal the items of seeds/manager/resource_slot_type.
func TestMigration0073AppConfigDefaultsSlotTypesEqualTheSeedFile(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../../seeds/manager/resource_slot_type/defaults.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var file slotTypeSeedFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	db := openThrough(t, appConfigDefaultsStep)
	checked := 0
	for _, it := range file.Items {
		if it.SlotName != "cpu" && it.SlotName != "mem" {
			continue
		}
		checked++
		want := []string{it.UUID, it.SlotName, it.SlotType, fmtBool(it.Required), it.DisplayName, it.Description, it.DisplayUnit, it.DisplayIcon,
			fmtBool(it.NumberFormat.Binary), itoa(it.NumberFormat.RoundLength), itoa(it.Rank)}
		var got [11]string
		err := db.QueryRowContext(t.Context(), `SELECT id::text, slot_name, slot_type, required::text, display_name, description, display_unit, display_icon,
			number_format_binary::text, number_format_round_length::text, rank::text FROM public.resource_slot_types WHERE slot_name = $1`, it.SlotName).
			Scan(&got[0], &got[1], &got[2], &got[3], &got[4], &got[5], &got[6], &got[7], &got[8], &got[9], &got[10])
		if err != nil {
			t.Fatal(err)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s column %d: migration %q, seed file %q", it.SlotName, i, got[i], want[i])
			}
		}
	}
	if checked != 2 {
		t.Fatalf("the seed file has %d of cpu and mem, want 2", checked)
	}
}

func fmtBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func itoa(n int) string { return strconv.Itoa(n) }
