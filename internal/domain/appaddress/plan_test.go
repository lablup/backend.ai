package appaddress_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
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

func TestTargetPlanOfThePreviousAddress(t *testing.T) {
	group := uuid.Must(uuid.NewV7())
	for name, c := range map[string]struct {
		change  func(*appaddress.Target)
		written bool
	}{
		"public":               {func(*appaddress.Target) {}, true},
		"new without domain":   {func(t *appaddress.Target) { t.Domain = "" }, true},
		"no previous":          {func(t *appaddress.Target) { t.Previous = nil }, false},
		"no ingress gateway":   {func(t *appaddress.Target) { t.Previous.HasIngressGateway = false }, false},
		"no domain":            {func(t *appaddress.Target) { t.Previous.Domain = "" }, false},
		"no replica group":     {func(t *appaddress.Target) { t.Groups = nil }, false},
		"no ext_authz":         {func(t *appaddress.Target) { t.Previous.Authenticated = true }, false},
		"waits without domain": {func(t *appaddress.Target) { t.Domain, t.Previous.Authenticated = "", true }, false},
		"ext_authz applied":    {func(t *appaddress.Target) { t.Previous.Authenticated, t.Previous.ExtAuthzApplied = true, true }, true},
		"new one has applied":  {func(t *appaddress.Target) { t.Previous.Authenticated, t.ExtAuthzApplied = true, true }, false},
	} {
		t.Run(name, func(t *testing.T) {
			target := appaddress.Target{Subdomain: "new", Domain: "open.example.com", Port: 443, HasIngressGateway: true,
				GatewayName: "open", Groups: []appaddress.TargetGroup{{ID: group, Weight: 100}},
				Previous: &appaddress.PreviousTarget{Subdomain: "old", Domain: "auth.example.com", Port: 8443,
					HasIngressGateway: true, GatewayName: "auth"}}
			c.change(&target)
			p := target.Plan()
			waits := target.Previous != nil && target.Previous.Authenticated && !target.Previous.ExtAuthzApplied
			if waits != (p.Reason == "the ext_authz settings of the ingress gateway of the previous address are not applied" &&
				p.State == appaddress.FrontendPending) {
				t.Fatalf("state = %q %q, want to wait: %t", p.State, p.Reason, waits)
			}
			if (p.Previous != nil) != c.written {
				t.Fatalf("previous = %+v, want one: %t", p.Previous, c.written)
			}
			if p.Previous == nil {
				return
			}
			if got := p.Previous; !got.Previous || got.Hostname != "old.auth.example.com" || got.Gateway.Name != "auth" ||
				got.Gateway.Port != 8443 || len(got.Groups) != 1 {
				t.Fatalf("previous = %+v", got)
			}
		})
	}
}

func TestAWriteOfAPlanThatChangedLeavesTheFrontendPending(t *testing.T) {
	plan := appaddress.Plan{URL: "https://a.apps.example.com"}
	changed := appaddress.Plan{URL: "https://b.apps.example.com"}
	for name, c := range map[string]struct {
		state appaddress.FrontendState
		now   appaddress.Plan
		want  appaddress.Record
	}{
		"applied": {state: appaddress.FrontendApplied, now: plan,
			want: appaddress.Record{State: appaddress.FrontendApplied, URL: plan.URL}},
		"failed": {state: appaddress.FrontendFailed, now: plan,
			want: appaddress.Record{State: appaddress.FrontendFailed, Reason: "reason"}},
		"changed": {state: appaddress.FrontendApplied, now: changed, want: appaddress.Record{State: appaddress.FrontendPending}},
	} {
		t.Run(name, func(t *testing.T) {
			write := appaddress.Write{Plan: plan, State: c.state}
			if c.state == appaddress.FrontendFailed {
				write.Reason = "reason"
			}
			if got := write.Record(c.now); got != c.want {
				t.Fatalf("record = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestASessionIsSentToWithoutAReplicaGroup(t *testing.T) {
	session := &appaddress.Session{ID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), Kernel: "main"}
	backend := entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))
	plan := appaddress.Target{Subdomain: "a", Domain: "apps.example.com", Port: 443, HasIngressGateway: true,
		Session: session, Backend: backend, Backends: []appaddress.Backend{{ID: backend}}, Previous: &appaddress.PreviousTarget{
			Subdomain: "old", Domain: "apps.example.com", Port: 443, HasIngressGateway: true},
	}.Plan()

	if plan.State != "" || plan.Address.Session != session || len(plan.Address.Groups) != 0 {
		t.Fatalf("plan = %+v, want the address of the session to be written", plan)
	}
	if plan.Previous == nil || plan.Previous.Session != session {
		t.Fatalf("previous = %+v, want the previous address of the session", plan.Previous)
	}
}

func TestASessionWithNoAppOfTheBackendFails(t *testing.T) {
	other := appaddress.Backend{ID: entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7()))}
	plan := appaddress.Target{Subdomain: "a", Domain: "apps.example.com", Port: 443, HasIngressGateway: true,
		Session: &appaddress.Session{ID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), Kernel: "main"},
		Backend: entity.NewFieldID[ingressfrontend.BackendKind](uuid.Must(uuid.NewV7())), Backends: []appaddress.Backend{other},
	}.Plan()
	if plan.State != appaddress.FrontendFailed || plan.Reason != appaddress.ReasonNoApp {
		t.Fatalf("state = %q %q, want failed with %q", plan.State, plan.Reason, appaddress.ReasonNoApp)
	}
}
