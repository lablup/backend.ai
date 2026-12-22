package modeldefinitionservice_test

import (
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
