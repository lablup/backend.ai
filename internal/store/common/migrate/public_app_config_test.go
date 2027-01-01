package migrate_test

import (
	"database/sql"
	"os"
	"testing"

	"go.yaml.in/yaml/v3"
)

const publicAppConfigStep = "public_app_config"

const (
	publicConfigDefinition = `SELECT id FROM public.app_config_definitions WHERE name = 'publicConfig'`
	publicConfigItem       = `SELECT a.id FROM public.app_config_allow_list a JOIN public.app_config_definitions d ON d.id = a.definition_id WHERE d.name = 'publicConfig'`
	publicConfigItemValues = `SELECT string_agg(a.scope_type || ':' || a.rank, ',') FROM public.app_config_allow_list a JOIN public.app_config_definitions d ON d.id = a.definition_id WHERE d.name = 'publicConfig'`
)

// wantPublicConfigGraph checks the self edges and the global scope of the definition and the item.
func wantPublicConfigGraph(t *testing.T, db *sql.DB) {
	t.Helper()
	for entityType, sel := range map[string]string{"app_config_definition": publicConfigDefinition, "app_config_allow_list": publicConfigItem} {
		if own, govern := selfEdges(t, db, entityType, sel); own != "1" || govern != "1" {
			t.Errorf("%s: self own %s, self govern %s, want 1 and 1", entityType, own, govern)
		}
		if own, govern := scopesOf(t, db, entityType, sel); own != "global" || govern != "global" {
			t.Errorf("%s: owned by %q, governed by %q, want global and global", entityType, own, govern)
		}
	}
}

func TestMigration0093PublicAppConfigMigrationInstallsTheDefinitionAndItem(t *testing.T) {
	t.Parallel()
	db := openThrough(t, publicAppConfigStep)

	wantText(t, db, "domainConfig,publicConfig,publicConfigByDomain,userConfig", `SELECT string_agg(name, ',' ORDER BY name) FROM public.app_config_definitions`)
	wantText(t, db, "public:100", publicConfigItemValues)
	wantPublicConfigGraph(t, db)
}

// A definition and an item that exist keep their values and get the node and edges they lack.
func TestMigration0093PublicAppConfigMigrationKeepsTheRowsThatExist(t *testing.T) {
	t.Parallel()
	db := openBefore(t, publicAppConfigStep)
	mustExec(t, db, `INSERT INTO public.app_config_definitions (name) VALUES ('publicConfig')`)
	mustExec(t, db, `INSERT INTO public.app_config_allow_list (definition_id, scope_type, rank)
		SELECT id, 'public', 7 FROM public.app_config_definitions WHERE name = 'publicConfig'`)
	definition, item := queryText(t, db, publicConfigDefinition), queryText(t, db, publicConfigItem)

	mustUpThrough(t, db, publicAppConfigStep)

	wantText(t, db, definition, publicConfigDefinition)
	wantText(t, db, item, publicConfigItem)
	wantText(t, db, "public:7", publicConfigItemValues)
	wantPublicConfigGraph(t, db)
}

// The three definitions of 0073, their items and the stored fragments stay as they were.
func TestMigration0093PublicAppConfigMigrationLeavesTheOtherRows(t *testing.T) {
	t.Parallel()
	db := openBefore(t, publicAppConfigStep)
	mustExec(t, db, `INSERT INTO public.app_config_allow_list (definition_id, scope_type, rank)
		SELECT id, 'public', 100 FROM public.app_config_definitions WHERE name = 'publicConfigByDomain'`)
	mustExec(t, db, `INSERT INTO public.app_config_fragments (definition_id, scope_type, settings)
		SELECT id, 'public', '{"a": 1}' FROM public.app_config_definitions WHERE name = 'publicConfigByDomain'`)
	rows := func() string {
		return queryText(t, db, `SELECT (SELECT string_agg(d::text, ';' ORDER BY d.name) FROM public.app_config_definitions d WHERE d.name <> 'publicConfig')
			|| (SELECT string_agg(a::text, ';' ORDER BY a.id) FROM public.app_config_allow_list a
				WHERE a.definition_id NOT IN (SELECT id FROM public.app_config_definitions WHERE name = 'publicConfig'))
			|| (SELECT string_agg(f::text, ';' ORDER BY f.id) FROM public.app_config_fragments f)`)
	}
	before := rows()

	mustUpThrough(t, db, publicAppConfigStep)

	if after := rows(); after != before {
		t.Errorf("the other rows changed:\n before %s\n after %s", before, after)
	}
}

type appConfigAllowListSeedFile struct {
	Items []struct {
		ConfigName string `yaml:"config_name"`
		ScopeType  string `yaml:"scope_type"`
		Rank       int    `yaml:"rank"`
	} `yaml:"items"`
}

// The publicConfig item of the migration equals the item of seeds/manager/app_config_allow_list.
func TestMigration0093PublicAppConfigItemEqualsTheSeedFile(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../../../seeds/manager/app_config_allow_list/defaults.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var file appConfigAllowListSeedFile
	if err := yaml.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, it := range file.Items {
		if it.ConfigName == "publicConfig" {
			want = append(want, it.ScopeType+":"+itoa(it.Rank))
		}
	}
	if len(want) != 1 {
		t.Fatalf("the seed file has %v of publicConfig, want 1 item", want)
	}
	wantText(t, openThrough(t, publicAppConfigStep), want[0], publicConfigItemValues)
}
