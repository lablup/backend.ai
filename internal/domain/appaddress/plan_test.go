package appaddress_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
)

func TestTargetPlan(t *testing.T) {
	receiving, empty := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	target := func(change func(*appaddress.Target)) appaddress.Target {
		out := appaddress.Target{Subdomain: "a", Domain: "apps.example.com", Port: 443, HasIngressGateway: true,
			Groups: []appaddress.TargetGroup{{ID: receiving, Weight: 60, Receiving: true}, {ID: empty, Weight: 40}}}
		change(&out)
		return out
	}
	for name, c := range map[string]struct {
		change  func(*appaddress.Target)
		state   appaddress.FrontendState
		reason  string
		url     string
		weights []int32
	}{
		"written": {change: func(*appaddress.Target) {}, url: "https://a.apps.example.com", weights: []int32{60, 0}},
		"another port": {change: func(t *appaddress.Target) { t.Port = 8443 },
			url: "https://a.apps.example.com:8443", weights: []int32{60, 0}},
		"no receiving replica": {change: func(t *appaddress.Target) { t.Groups[0].Receiving = false },
			url: "https://a.apps.example.com", weights: []int32{60, 40}},
		"no ingress gateway": {change: func(t *appaddress.Target) { t.HasIngressGateway, t.Domain = false, "" },
			state: appaddress.FrontendFailed, reason: appaddress.ReasonNoIngressGateway},
		"no domain": {change: func(t *appaddress.Target) { t.Domain = "" },
			state: appaddress.FrontendFailed, reason: appaddress.ReasonNoDomain},
		"no ext_authz": {change: func(t *appaddress.Target) { t.Authenticated = true },
			state: appaddress.FrontendPending, reason: appaddress.ReasonNoExtAuthz},
		"ext_authz applied": {change: func(t *appaddress.Target) { t.Authenticated, t.ExtAuthzApplied = true, true },
			url: "https://a.apps.example.com", weights: []int32{60, 0}},
		"no replica group": {change: func(t *appaddress.Target) { t.Groups = nil },
			state: appaddress.FrontendPending, reason: appaddress.ReasonNoGroups},
	} {
		t.Run(name, func(t *testing.T) {
			p := target(c.change).Plan()
			if p.State != c.state || p.Reason != c.reason {
				t.Fatalf("state = %q %q, want %q %q", p.State, p.Reason, c.state, c.reason)
			}
			if c.state != "" {
				return
			}
			var weights []int32
			for _, g := range p.Address.Groups {
				weights = append(weights, g.Weight)
			}
			if p.URL != c.url || !slices.Equal(weights, c.weights) {
				t.Fatalf("plan = %s %v, want %s %v", p.URL, weights, c.url, c.weights)
			}
		})
	}
}
