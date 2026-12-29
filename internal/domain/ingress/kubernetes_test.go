package ingress_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingress"
)

func TestKubernetesSettings(t *testing.T) {
	cases := []struct {
		namespace, name string
		ok              bool
	}{
		{"backend-ai", "apps", true},
		{"backend-ai", "apps.external", true},
		{"", "apps", false},
		{"backend-ai", "", false},
		{"Backend", "apps", false},
		{"a.b", "apps", false},
		{strings.Repeat("a", 64), "apps", false},
		{"backend-ai", "apps..external", false},
		{"backend-ai", strings.Repeat("a", 254), false},
	}
	for _, c := range cases {
		err := ingress.KubernetesSettings{GatewayNamespace: c.namespace, GatewayName: c.name}.Validate(errcode.Create)
		if c.ok != (err == nil) {
			t.Errorf("%q/%q: %v", c.namespace, c.name, err)
			continue
		}
		if k, _ := errcode.KindOf(err); !c.ok && k != errcode.InvalidInput {
			t.Errorf("%q/%q: %v, want InvalidInput", c.namespace, c.name, err)
		}
	}
}

// The unique index of the Gateway reads these keys of the settings column.
func TestKubernetesSettingsKeysMatchTheGatewayIndex(t *testing.T) {
	b, err := json.Marshal(ingress.KubernetesSettings{GatewayNamespace: "ns", GatewayName: "gw"})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"gateway_namespace":"ns","gateway_name":"gw"}`; got != want {
		t.Errorf("settings = %s, want %s", got, want)
	}
}
