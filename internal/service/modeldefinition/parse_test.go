package modeldefinitionservice_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	modeldefinitionservice "github.com/lablup/backend.ai/internal/service/modeldefinition"
)

func TestParse(t *testing.T) {
	const base = `{"models": [{"service": {"port": 1234, "health_check": {"enable": true, "path": "/base"}}}]}`
	for _, c := range []struct {
		name, file, content string
		port                int32
		path                string
	}{
		{"yaml", "m.yaml", "models:\n- name: m\n  service:\n    port: 8000\n    health-check:\n      path: /ready\n", 8000, "/ready"},
		{"toml", "m.toml", "[[models]]\nname = \"m\"\n[models.service]\nport = 8000\n[models.service.health_check]\npath = \"/ready\"\n", 8000, "/ready"},
		{"a quoted port and no health check keeps the one below", "m.yml", "models: [{service: {port: '8000'}}]", 8000, "/base"},
		{"keys and numbers JSON cannot hold", "m.yml", "models: [{service: {port: 8000}, metadata: {1: a, x: .nan, y: .inf}}]", 8000, "/base"},
		{"a toml number JSON cannot hold", "m.toml", "[[models]]\nx = nan\n[models.service]\nport = 8000\n", 8000, "/base"},
		{"an alias", "m.yml", "p: &p 8000\nmodels: [{service: {port: *p}}]", 8000, "/base"},
		{"a null health check is off", "m.yml", "models: [{service: {health_check: null}}]", 1234, ""},
		{"an empty health check is off", "m.yml", "models: [{service: {health_check: {}}}]", 1234, ""},
	} {
		definition, ok, err := modeldefinitionservice.Parse(c.file, []byte(c.content))
		if err != nil || !ok {
			t.Errorf("%s: %v %v", c.name, ok, err)
			continue
		}
		s, err := deployment.ServingOf(deployment.DefinitionLayer{Raw: []byte(base)}, deployment.DefinitionLayer{Raw: definition})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		path := ""
		if s.HealthCheck != nil {
			path = s.HealthCheck.Path
		}
		if len(s.Ports) != 1 || s.Ports[0].Port != c.port || path != c.path {
			t.Errorf("%s: %+v, health check %q", c.name, s.Ports, path)
		}
	}
	for file, content := range map[string]string{"m.yaml": "", "n.yml": "null", "m.toml": "# none\n"} {
		if _, ok, err := modeldefinitionservice.Parse(file, []byte(content)); ok || err != nil {
			t.Errorf("%s %q: %v %v, want nothing", file, content, ok, err)
		}
	}
	for file, content := range map[string]string{"m.yaml": "- a", "n.yaml": "a: [", "m.toml": "a =", "m.json": "{}", "o.yaml": "models: 1"} {
		if _, _, err := modeldefinitionservice.Parse(file, []byte(content)); err == nil {
			t.Errorf("%s %q: no error", file, content)
		}
	}
}

// A YAML file that its aliases make huge is refused before it is expanded.
func TestParseRefusesAnAliasBomb(t *testing.T) {
	refs := func(name string, n int) string { return "[" + strings.Repeat("*"+name+",", n) + "]" }
	nested := func(open, close string) string {
		doc := "a0: &a0 " + open + "x" + close + "\n"
		for i := 1; i < 10; i++ {
			prev := fmt.Sprintf("*a%d", i-1)
			items := make([]string, 10)
			for k := range items {
				if open == "{" {
					items[k] = fmt.Sprintf("k%d: %s", k, prev)
				} else {
					items[k] = prev
				}
			}
			doc += fmt.Sprintf("a%d: &a%d %s%s%s\n", i, i, open, strings.Join(items, ", "), close)
		}
		return doc
	}
	for name, content := range map[string]string{
		"a large string named often": "a: &a " + strings.Repeat("x", 500_000) + "\nb: " + refs("a", 100_000),
		"nested sequences":           nested("[", "]"),
		"nested mappings":            strings.Replace(nested("{", "}"), "{x}", "{x: y}", 1),
		"an alias of itself":         "a: &a [*a]",
		"a mapping of itself":        "a: &a {b: *a}",
	} {
		if _, _, err := modeldefinitionservice.Parse("m.yaml", []byte(content)); err == nil || !strings.Contains(err.Error(), "aliases written out") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A file nested too deep or with too many keys in a mapping is refused before it is built. The
// sizes are small, so a parser with no limit would still not take much memory.
func TestParseLimits(t *testing.T) {
	deep := strings.Repeat("a.", 2000) + "a"
	var tables, keys, yamlKeys strings.Builder
	for i := range 1001 {
		fmt.Fprintf(&tables, "[t%d]\n", i)
		fmt.Fprintf(&keys, "k%d = 1\n", i)
		fmt.Fprintf(&yamlKeys, "k%d: 1\n", i)
	}
	for name, c := range map[string]struct{ file, content, want string }{
		"a long table name":   {"m.toml", "[" + deep + "]\n", "nested over"},
		"a long dotted key":   {"m.toml", deep + " = 1\n", "nested over"},
		"deep inline tables":  {"m.toml", "x = " + strings.Repeat("{a=", 500) + "1" + strings.Repeat("}", 500), "nested over"},
		"deep arrays":         {"m.toml", "x = " + strings.Repeat("[", 500) + strings.Repeat("]", 500), "nested over"},
		"deep YAML":           {"m.yaml", "x: " + strings.Repeat("[", 500) + strings.Repeat("]", 500), "nested over"},
		"many tables":         {"m.toml", tables.String(), "over 1000 keys"},
		"many keys":           {"m.toml", keys.String(), "over 1000 keys"},
		"many YAML keys":      {"m.yaml", yamlKeys.String(), "over 1000 keys"},
		"many inline entries": {"m.toml", "x = {" + strings.ReplaceAll(strings.TrimSpace(keys.String()), "\n", ", ") + "}", "over 1000 keys"},
	} {
		if _, _, err := modeldefinitionservice.Parse(c.file, []byte(c.content)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	dots := strings.Repeat("a.{[", 1000)
	normal := "# " + dots + "\n[[models]]\nname = \"" + dots + "\"\nbasic = \"\"\"\n" + dots + "\n\"\"\"\nliteral = '''\n" + dots +
		"\n'''\n\"" + dots + "\" = 1\n[models.service]\nport = 8000\n" + strings.Repeat("[[models]]\n", 2000)
	if _, ok, err := modeldefinitionservice.Parse("m.toml", []byte(normal)); !ok || err != nil {
		t.Errorf("dots and brackets in strings and comments: %v %v", ok, err)
	}
}

// The keys and table headers of a TOML document are limited in all, over many small tables.
func TestParseLimitsTheEntriesOfATOMLDocument(t *testing.T) {
	document := func(tables, keys int) []byte {
		var b strings.Builder
		for i := range tables {
			fmt.Fprintf(&b, "[t%d]\n", i)
			for k := range keys {
				fmt.Fprintf(&b, "k%d = 1\n", k)
			}
		}
		return []byte(b.String())
	}
	if _, _, err := modeldefinitionservice.Parse("m.toml", document(100, 99)); err != nil {
		t.Errorf("10,000 entries: %v", err)
	}
	for name, data := range map[string][]byte{
		"tables with keys": document(100, 100),
		"array headers":    []byte(strings.Repeat("[[a]]\n", 10_001)),
		"inline tables":    []byte("a = [" + strings.Repeat("{b=1},", 10_000) + "]\n"),
	} {
		if _, _, err := modeldefinitionservice.Parse("m.toml", data); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
