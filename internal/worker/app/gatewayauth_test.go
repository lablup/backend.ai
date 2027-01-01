package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lablup/backend.ai/internal/worker/app"
)

func TestReadGatewayAuthConfig(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		body string
		ok   bool
	}{
		"the example":          {body: "", ok: true},
		"no origins":           {body: `{"api":{"service":"manager-api","port":8081}}`, ok: true},
		"no api":               {body: `{"webui_origins":["https://webui.example.com"]}`},
		"no port":              {body: `{"api":{"service":"manager-api"}}`},
		"a host as a service":  {body: `{"api":{"service":"manager.example.com","port":80}}`},
		"an origin with path":  {body: `{"api":{"service":"a","port":80},"webui_origins":["https://webui.example.com/"]}`},
		"an unknown key":       {body: `{"api":{"service":"a","port":80},"path":"/x"}`},
		"text after the value": {body: `{"api":{"service":"a","port":80}} {}`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join("..", "..", "..", "deploy", "k8s", "worker-gateway-auth.example.json")
			if tt.body != "" {
				file = filepath.Join(t.TempDir(), "gateway-auth.json")
				if err := os.WriteFile(file, []byte(tt.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := app.ReadGatewayAuthConfig(file); (err == nil) != tt.ok {
				t.Errorf("ReadGatewayAuthConfig() error = %v, want ok %v", err, tt.ok)
			}
		})
	}
}
