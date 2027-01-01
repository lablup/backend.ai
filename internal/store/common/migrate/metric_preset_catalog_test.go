package migrate_test

import (
	"database/sql"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/lablup/backend.ai/internal/dbtest/migrationtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

const metricPresetCatalogStep = "metric_preset_catalog"

type catalogSeedPreset struct {
	ID         string  `yaml:"id"`
	Name       string  `yaml:"name"`
	MetricName string  `yaml:"metric_name"`
	Template   string  `yaml:"query_template"`
	Window     *string `yaml:"time_window"`
}

func catalogSeedPresets(t *testing.T, dir string) map[string]catalogSeedPreset {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]catalogSeedPreset{}
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var file struct {
			Items []catalogSeedPreset `yaml:"items"`
		}
		if err := yaml.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		for _, p := range file.Items {
			out[p.ID] = p
		}
	}
	return out
}

// noSpace is the query without the white space, which a folded YAML scalar adds.
func noSpace(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
}

// The templates of the seed presets of the earlier release turn into the ones the seed files hold.
func TestMigration0086MetricPresetCatalogTurnsTheSeedTemplatesIntoPromQL(t *testing.T) {
	t.Parallel()
	before := catalogSeedPresets(t, "../../../service/metricpreset/testdata/before_0086")
	after := catalogSeedPresets(t, "../../../../seeds/manager/metric_preset")
	db := openBefore(t, metricPresetCatalogStep)
	for id, p := range before {
		mustExec(t, db, `INSERT INTO public.metric_presets (id, name, metric_name, query_template, time_window, rank)
			VALUES ($1, $2, $3, $4, $5, 0)
			ON CONFLICT (id) DO UPDATE SET query_template = EXCLUDED.query_template, time_window = EXCLUDED.time_window`,
			id, p.Name, p.MetricName, p.Template, p.Window)
	}
	stamps := queryText(t, db, `SELECT string_agg(id || ' ' || updated_at, ',' ORDER BY id) FROM public.metric_presets`)

	mustUpThrough(t, db, metricPresetCatalogStep)

	for id, p := range before {
		got := queryText(t, db, `SELECT query_template FROM public.metric_presets WHERE id = '`+id+`'`)
		if noSpace(got) != noSpace(after[id].Template) {
			t.Errorf("%s:\n got %s\nwant %s", p.Name, got, after[id].Template)
		}
		window := queryText(t, db, `SELECT COALESCE(time_window, '') FROM public.metric_presets WHERE id = '`+id+`'`)
		want := ""
		if w := after[id].Window; w != nil {
			want = *w
		}
		if window != want {
			t.Errorf("%s: time_window = %q, want %q", p.Name, window, want)
		}
	}
	wantText(t, db, stamps, `SELECT string_agg(id || ' ' || updated_at, ',' ORDER BY id) FROM public.metric_presets`)
}

// noticingBefore is openBefore with the NOTICE texts of the migrations kept.
func noticingBefore(t *testing.T, name string) (*sql.DB, func() []string) {
	t.Helper()
	pool := migrationtest.NewFrom(t, migrationFiles(t, name, false))
	var mu sync.Mutex
	var details []string
	previous := slog.Default()
	slog.SetDefault(slog.New(handlerFunc(func(r slog.Record) {
		mu.Lock()
		defer mu.Unlock()
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "detail" {
				details = append(details, a.Value.String())
			}
			return true
		})
	})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	db := migrate.Open(pool.Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	return db, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(details)
	}
}

// A template a user wrote is converted by the same rules. One that may not be PromQL, or may not mean
// the same, after that is named in a NOTICE and does not stop the migration.
func TestMigration0086MetricPresetCatalogConvertsUserTemplates(t *testing.T) {
	cases := []struct {
		name, template, want, window string
		noticed                      bool
	}{
		{"labels first", `m{${{labels}},a="b"}`, `m{a="b"}`, "", false},
		{"labels last", `m{a="b", ${{labels}}}`, `m{a="b"}`, "", false},
		{"labels alone", `sum(m{${{labels}}})`, `sum(m)`, "", false},
		{"window", `rate(m[${{window}}])`, `rate(m[5m])`, "5m", false},
		{"group by alone", `sum by (${{group_by}})(m)`, `sum(m)`, "", false},
		{"group by after", `sum(m) by (${{ group_by }})`, `sum(m)`, "", false},
		{"group by with a label", `sum by (a,${{group_by}})(m)`, `sum by (a)(m)`, "", false},
		{"group by before a label", `sum by (${{group_by}}, a)(m)`, `sum by (a)(m)`, "", false},
		{"group by in capitals", `sum BY (${{group_by}})(m)`, `sum(m)`, "", false},
		{"without", `sum without (${{group_by}})(m)`, `sum without ()(m)`, "", true},
		{"without with a label", `sum without (a,${{group_by}})(m)`, `sum without (a)(m)`, "", true},
		{"on", `a * on (${{group_by}}) b`, `a * on () b`, "", true},
		{"ignoring", `a / ignoring (${{group_by}}) b`, `a / ignoring () b`, "", true},
		{"group left", `a * on (x) group_left (${{group_by}}) b`, `a * on (x) group_left () b`, "", true},
		{"braces in a value", `m{${{labels}},path="/a{}"}`, `m{path="/a{}"}`, "", false},
		{"no name with a value", `{job="a",${{labels}}}`, `{job="a"}`, "", false},
		{"no name with a regexp", `{${{labels}},__name__=~"vllm:.*"}`, `{__name__=~"vllm:.*"}`, "", false},
		{"no name with alternatives", `{${{labels}},__name__=~"a|b"}`, `{__name__=~"a|b"}`, "", false},
		{"no name with single quotes", `{${{labels}},job='a'}`, `{job='a'}`, "", false},
		{"no name with a non-empty check", `{${{labels}},mode!=""}`, `{mode!=""}`, "", false},
		{"no name with any value", `{${{labels}},job=~".*"}`, `{job=~".*"}`, "", true},
		{"no name after and", `a and {${{labels}}}`, `a and {}`, "", true},
		{"no name with a negation", `sum({${{labels}},mode!="idle"})`, `sum({mode!="idle"})`, "", true},
		{"plain", `up`, `up`, "", false},
	}
	db, notices := noticingBefore(t, metricPresetCatalogStep)
	for _, c := range cases {
		mustExec(t, db, `INSERT INTO public.metric_presets (name, metric_name, query_template, rank) VALUES ($1, 'm', $2, 0)`, c.name, c.template)
	}
	const (
		role   = "0192a1b2-0850-7000-8000-000000000002"
		preset = "0192a1b2-0850-7000-8000-000000000001"
		other  = "0192a1b2-0850-7000-8000-000000000003"
	)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id)
		SELECT 'metric_preset', id FROM public.metric_presets WHERE name = 'plain' ON CONFLICT DO NOTHING`)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('resource_preset', '`+other+`')`)
	mustExec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value)
		SELECT 'metric_preset', id, 'k', 'v' FROM public.metric_presets WHERE name = 'plain'`)
	mustExec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value) VALUES ('resource_preset', '`+other+`', 'k', 'v')`)
	mustExec(t, db, `INSERT INTO public.roles (id, name, source, state, scope_type, scope_id)
		VALUES ('`+role+`', 'catalog', 'custom', 'ready', 'resource_preset', '`+other+`')`)
	mustExec(t, db, `INSERT INTO public.permissions (role_id, entity_type, permission, all_fields) VALUES
		('`+role+`', 'metric_preset', 1, true), ('`+role+`', 'metric_preset_category', 1, true), ('`+role+`', 'resource_preset', 1, true)`)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ('`+preset+`', 'catalog', 'domain')`)
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission) VALUES
		('`+preset+`', 'metric_preset', 1), ('`+preset+`', 'metric_preset_category', 1), ('`+preset+`', 'resource_preset', 1)`)

	mustUpThrough(t, db, metricPresetCatalogStep)

	logged := strings.Join(notices(), "\n")
	for _, c := range cases {
		wantText(t, db, c.want, `SELECT query_template FROM public.metric_presets WHERE name = '`+c.name+`'`)
		wantText(t, db, c.window, `SELECT COALESCE(time_window, '') FROM public.metric_presets WHERE name = '`+c.name+`'`)
		if got := strings.Contains(logged, "("+c.name+")"); got != c.noticed {
			t.Errorf("%s: noticed = %v, want %v", c.name, got, c.noticed)
		}
	}
	for _, table := range []string{"virtual_entities", "entity_labels", "permissions", "role_permission_presets"} {
		if n := count(t, db, `SELECT count(*) FROM public.`+table+` WHERE entity_type IN ('metric_preset', 'metric_preset_category')`); n != 0 {
			t.Errorf("%s keeps %d rows", table, n)
		}
		if n := count(t, db, `SELECT count(*) FROM public.`+table+` WHERE entity_type = 'resource_preset'`); n == 0 {
			t.Errorf("%s lost the rows of another entity", table)
		}
	}
}
