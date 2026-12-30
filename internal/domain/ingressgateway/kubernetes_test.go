package ingressgateway_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
)

func TestGateway(t *testing.T) {
	label := strings.Repeat("a", 63)
	cases := []struct {
		namespace, name string
		ok              bool
	}{
		{"backend-ai", "apps", true},
		{"backend-ai", "apps." + label, true},
		{"", "apps", false},
		{"backend-ai", "", false},
		{"Backend", "apps", false},
		{"a.b", "apps", false},
		{label + "a", "apps", false},
		{"backend-ai", "apps..external", false},
		{"backend-ai", "apps." + label + "a", false},
		{"backend-ai", strings.Repeat(label+".", 3) + label, false},
	}
	for _, c := range cases {
		err := ingressgateway.Gateway{Namespace: c.namespace, Name: c.name}.Validate(errcode.Create)
		if c.ok != (err == nil) {
			t.Errorf("%q/%q: %v", c.namespace, c.name, err)
			continue
		}
		if k, _ := errcode.KindOf(err); !c.ok && k != errcode.InvalidInput {
			t.Errorf("%q/%q: %v, want InvalidInput", c.namespace, c.name, err)
		}
	}
}

func TestKubernetesTakesNoSettings(t *testing.T) {
	r, err := ingressgateway.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Validate(errcode.Create, ingressgateway.KindKubernetes, json.RawMessage(`{}`), nil); err != nil {
		t.Errorf("empty settings: %v", err)
	}
	_, err = r.Validate(errcode.Create, ingressgateway.KindKubernetes, json.RawMessage(`{"gateway_name":"apps"}`), nil)
	if k, _ := errcode.KindOf(err); k != errcode.InvalidInput || !strings.Contains(err.Error(), "settings.gateway_name") {
		t.Errorf("an unknown field: %v, want InvalidInput at settings.gateway_name", err)
	}
}
