package deployment_test

import (
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func ports(numbers ...int32) deployment.RevisionPorts {
	var out deployment.RevisionPorts
	for _, n := range numbers {
		out.Ports = append(out.Ports, deployment.Port{Port: n, Protocol: deployment.PortHTTP})
	}
	return out
}

func TestRoutePort(t *testing.T) {
	two, other := int32(90), int32(70)
	pending := deployment.RevisionPorts{NamesModel: true}
	for name, tt := range map[string]struct {
		revision deployment.RevisionPorts
		chosen   *int32
		want     int32
		served   bool
	}{
		"the first port":            {ports(80, 90), nil, 80, true},
		"the chosen port":           {ports(80, 90), &two, 90, true},
		"the chosen port is absent": {ports(80, 90), &other, 80, true},
		"no ports":                  {ports(), nil, 0, false},
		"a port not filled yet":     {pending, &two, 0, true},
	} {
		got, served := tt.revision.RoutePort(tt.chosen)
		var n int32
		if got != nil {
			n = got.Port
		}
		if n != tt.want || served != tt.served {
			t.Errorf("%s: port %d served %v, want %d %v", name, n, served, tt.want, tt.served)
		}
	}
}

func TestCheckRouteRequest(t *testing.T) {
	chosen := int32(90)
	pending := deployment.RevisionPorts{NamesModel: true}
	for name, tt := range map[string]struct {
		settings deployment.RouteSettings
		serving  []deployment.RevisionPorts
		refused  bool
	}{
		"a port of every revision":  {deployment.RouteSettings{Port: &chosen}, []deployment.RevisionPorts{ports(90), ports(80, 90)}, false},
		"a port one revision lacks": {deployment.RouteSettings{Port: &chosen}, []deployment.RevisionPorts{ports(90), ports(80)}, true},
		"a port of a pending one":   {deployment.RouteSettings{Port: &chosen}, []deployment.RevisionPorts{pending}, true},
		"open with ports":           {deployment.RouteSettings{OpenToPublic: true}, []deployment.RevisionPorts{ports(80)}, false},
		"open with no ports":        {deployment.RouteSettings{OpenToPublic: true}, []deployment.RevisionPorts{ports()}, true},
		"open with pending ports":   {deployment.RouteSettings{OpenToPublic: true}, []deployment.RevisionPorts{pending}, false},
		"nothing asked":             {deployment.RouteSettings{}, []deployment.RevisionPorts{ports()}, false},
	} {
		err := deployment.CheckRouteRequest(errcode.Update, tt.settings, tt.serving)
		if kind, ok := errcode.KindOf(err); tt.refused != (err != nil) || (err != nil && (!ok || kind != errcode.InvalidInput)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestActivationCheck(t *testing.T) {
	chosen := int32(90)
	pending := deployment.RevisionPorts{NamesModel: true}
	tcp := deployment.RevisionPorts{Ports: []deployment.Port{{Port: 90, Protocol: deployment.PortTCP}}}
	port := deployment.ActivationBackend{Port: &chosen, Addressed: true}
	first := deployment.ActivationBackend{Addressed: true}
	released := deployment.ActivationBackend{Port: &chosen}
	served := []deployment.RevisionPorts{ports(90)}
	for name, tt := range map[string]struct {
		backends []deployment.ActivationBackend
		serving  []deployment.RevisionPorts
		next     deployment.RevisionPorts
		refused  bool
	}{
		"the port of a frontend stays":       {[]deployment.ActivationBackend{port}, served, ports(80, 90), false},
		"the port of a frontend goes":        {[]deployment.ActivationBackend{port}, served, ports(80), true},
		"the port of a frontend is not HTTP": {[]deployment.ActivationBackend{port}, served, tcp, true},
		"the port of a release goes":         {[]deployment.ActivationBackend{released}, served, ports(80), false},
		"the first port of a frontend moves": {[]deployment.ActivationBackend{first}, served, ports(80), false},
		"the first port is not HTTP":         {[]deployment.ActivationBackend{first}, nil, tcp, true},
		"no ports over an ingress":           {[]deployment.ActivationBackend{released}, nil, ports(), true},
		"no ports over a served port":        {nil, served, ports(), true},
		"no ports with nothing served":       {nil, []deployment.RevisionPorts{ports()}, ports(), false},
		"a pending revision over an ingress": {[]deployment.ActivationBackend{port}, served, pending, false},
		"other ports with no ingress":        {nil, served, ports(80), false},
	} {
		err := deployment.Activation{Backends: tt.backends, Serving: tt.serving, Next: tt.next}.Check(errcode.Update)
		if kind, ok := errcode.KindOf(err); tt.refused != (err != nil) || (err != nil && (!ok || kind != errcode.Conflict)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestCheckFirstPort(t *testing.T) {
	err := deployment.CheckFirstPort(errcode.Create, []deployment.RevisionPorts{ports()})
	if err == nil || !strings.Contains(err.Error(), "no port for the ingress") {
		t.Errorf("a revision with no port: %v", err)
	}
	pending := deployment.RevisionPorts{NamesModel: true}
	if err := deployment.CheckFirstPort(errcode.Create, []deployment.RevisionPorts{ports(80), pending}); err != nil {
		t.Errorf("revisions with a port or a pending one: %v", err)
	}
}
