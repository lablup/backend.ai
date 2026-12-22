package migrate_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"go.yaml.in/yaml/v3"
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
func TestMetricPresetCatalogTurnsTheSeedTemplatesIntoPromQL(t *testing.T) {
	t.Parallel()
	before := catalogSeedPresets(t, "../../../service/metricpreset/testdata/before_0085")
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

// A template a user wrote is converted by the same rules.
func TestMetricPresetCatalogConvertsUserTemplates(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, template, want, window string }{
		{"labels first", `m{${{labels}},a="b"}`, `m{a="b"}`, ""},
		{"labels last", `m{a="b", ${{labels}}}`, `m{a="b"}`, ""},
		{"labels alone", `sum(m{${{labels}}})`, `sum(m)`, ""},
		{"window", `rate(m[${{window}}])`, `rate(m[5m])`, "5m"},
		{"group by alone", `sum by (${{group_by}})(m)`, `sum(m)`, ""},
		{"group by after", `sum(m) by (${{ group_by }})`, `sum(m)`, ""},
		{"group by with a label", `sum by (a,${{group_by}})(m)`, `sum by (a)(m)`, ""},
		{"group by before a label", `sum by (${{group_by}}, a)(m)`, `sum by (a)(m)`, ""},
		{"without", `sum without (${{group_by}})(m)`, `sum without ()(m)`, ""},
		{"plain", `up`, `up`, ""},
	}
	db := openBefore(t, metricPresetCatalogStep)
	for _, c := range cases {
		mustExec(t, db, `INSERT INTO public.metric_presets (name, metric_name, query_template, rank) VALUES ($1, 'm', $2, 0)`, c.name, c.template)
	}
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id)
		SELECT 'metric_preset', id FROM public.metric_presets WHERE name = 'plain' ON CONFLICT DO NOTHING`)
	mustExec(t, db, `INSERT INTO public.entity_labels (entity_type, entity_id, key, value)
		SELECT 'metric_preset', id, 'k', 'v' FROM public.metric_presets WHERE name = 'plain'`)
	mustExec(t, db, `INSERT INTO public.role_presets (id, name, scope_type) VALUES ('0192a1b2-0850-7000-8000-000000000001', 'catalog', 'domain')`)
	mustExec(t, db, `INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		VALUES ('0192a1b2-0850-7000-8000-000000000001', 'metric_preset', 1)`)

	mustUpThrough(t, db, metricPresetCatalogStep)

	for _, c := range cases {
		wantText(t, db, c.want, `SELECT query_template FROM public.metric_presets WHERE name = '`+c.name+`'`)
		wantText(t, db, c.window, `SELECT COALESCE(time_window, '') FROM public.metric_presets WHERE name = '`+c.name+`'`)
	}
	for _, table := range []string{"virtual_entities", "entity_labels", "permissions", "role_permission_presets"} {
		if n := count(t, db, `SELECT count(*) FROM public.`+table+` WHERE entity_type IN ('metric_preset', 'metric_preset_category')`); n != 0 {
			t.Errorf("%s keeps %d rows", table, n)
		}
	}
}
