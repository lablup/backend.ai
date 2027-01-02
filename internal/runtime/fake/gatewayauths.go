package fake

import (
	"context"
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
)

// KernelNamespace is the kernel namespace of the fake cluster.
const KernelNamespace = "backend-ai"

// codeSpecConflict is the code of the Kubernetes runtime for an object it did not make.
const codeSpecConflict = "spec_conflict"

// The kinds of the two policies of the settings, as the Kubernetes runtime names them.
const (
	kindSecurityPolicy      = "SecurityPolicy"
	kindClientTrafficPolicy = "ClientTrafficPolicy"
)

// Parent is a parent of a route that Backend.AI did not make.
type Parent struct {
	// Kind is Gateway when empty.
	Kind string
	Name string
	// Namespace is the kernel namespace when empty.
	Namespace string
}

// otherRoute is a route that Backend.AI did not make.
type otherRoute struct {
	name   string
	parent Parent
}

// gatewaySettings is what the fake cluster holds of one Gateway.
type gatewaySettings struct {
	auth   gatewayauth.Auth
	status gatewayauth.Status
}

// GatewayAuths is the fake runtime of the authentication of Gateways. Build it with
// NewGatewayAuths.
type GatewayAuths struct {
	apps *AppAddresses

	mu       sync.Mutex
	settings map[string]gatewaySettings
	// foreign holds, for each Gateway, the kinds of the policies of the name that Backend.AI did
	// not make.
	foreign map[string]map[string]bool
	// routes are the routes that Backend.AI did not make.
	routes   []otherRoute
	failNext error
}

// NewGatewayAuths returns an empty runtime whose routes are those of apps.
func NewGatewayAuths(apps *AppAddresses) *GatewayAuths {
	return &GatewayAuths{
		apps: apps, settings: map[string]gatewaySettings{}, foreign: map[string]map[string]bool{},
	}
}

// ApplyGatewayAuth records the settings of the Gateway. Settings that change are not accepted
// again until SetStatus.
func (g *GatewayAuths) ApplyGatewayAuth(_ context.Context, auth gatewayauth.Auth) (gatewayauth.Reply, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.takeFailure(); err != nil {
		return gatewayauth.Reply{}, err
	}
	if !regexp.MustCompile(gatewayauth.TokenPattern).MatchString(string(auth.Token)) {
		return gatewayauth.Reply{Rejected: true, Code: codeInvalid, Message: "the component token is not allowed"}, nil
	}
	if len(g.foreign[auth.Gateway]) > 0 {
		return gatewayauth.Reply{Rejected: true, Code: codeSpecConflict, Message: foreignMessage(auth.Gateway)}, nil
	}
	if cur, ok := g.settings[auth.Gateway]; !ok || cur.auth != auth {
		g.settings[auth.Gateway] = gatewaySettings{auth: auth, status: gatewayauth.Status{Reason: "not accepted yet"}}
	}
	return gatewayauth.Reply{}, nil
}

// ObserveGatewayAuth returns the status set for the settings of the Gateway of want: not applied
// until SetStatus, or while they differ from want in anything but the token.
func (g *GatewayAuths) ObserveGatewayAuth(_ context.Context, want gatewayauth.Auth) (gatewayauth.Status, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := g.takeFailure(); err != nil {
		return gatewayauth.Status{}, err
	}
	cur, ok := g.settings[want.Gateway]
	status := gatewayauth.Status{Reason: "the settings are absent"}
	if ok {
		status = cur.status
		want.Token = cur.auth.Token
		status.Written = cur.auth == want
		if !status.Written {
			status = gatewayauth.Status{Reason: "the settings were changed"}
		}
	}
	foreign := g.foreign[want.Gateway]
	if len(foreign) > 0 {
		status = gatewayauth.Status{Reason: foreignMessage(want.Gateway)}
	}
	if ok && !foreign[kindClientTrafficPolicy] {
		sum := sha256.Sum256([]byte(cur.auth.Token))
		status.TokenHash = sum[:]
	}
	return status, nil
}

// DeleteGatewayAuth forgets the settings of the Gateway, unless a route other than those of the
// public frontends may still send through it.
func (g *GatewayAuths) DeleteGatewayAuth(_ context.Context, deletion gatewayauth.Deletion) (gatewayauth.Removal, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	var removal gatewayauth.Removal
	if err := g.takeFailure(); err != nil {
		return removal, err
	}
	foreign := g.foreign[deletion.Gateway]
	for _, kind := range []string{kindClientTrafficPolicy, kindSecurityPolicy} {
		if foreign[kind] {
			removal.Foreign = append(removal.Foreign, kind)
		}
	}
	// The settings are of Backend.AI as long as one of the two policies is.
	if _, ok := g.settings[deletion.Gateway]; !ok || len(removal.Foreign) == 2 {
		return removal, nil
	}
	removal.Kept = g.keptRoutes(deletion)
	if removal.Deleted() {
		delete(g.settings, deletion.Gateway)
	}
	return removal, nil
}

func (g *GatewayAuths) keptRoutes(deletion gatewayauth.Deletion) []gatewayauth.Route {
	var kept []gatewayauth.Route
	for _, frontend := range g.apps.frontendsOf(deletion.Gateway) {
		if address, _ := g.apps.Address(frontend); address.Hostname != deletion.PublicHosts[frontend] {
			kept = append(kept, gatewayauth.Route{Name: "app-" + frontend.String(), Frontend: &frontend})
		}
	}
	// As in Kubernetes, the route of a previous address is not the one of a public frontend.
	for _, frontend := range g.apps.previousOf(deletion.Gateway) {
		kept = append(kept, gatewayauth.Route{Name: "app-" + frontend.String() + "-previous"})
	}
	for _, route := range g.routes {
		if route.parent.maySendThrough(deletion.Gateway) {
			kept = append(kept, gatewayauth.Route{Name: route.name})
		}
	}
	slices.SortFunc(kept, func(a, b gatewayauth.Route) int { return strings.Compare(a.Name, b.Name) })
	return kept
}

// maySendThrough reports whether the parent is the Gateway, or a ListenerSet of any Gateway.
func (p Parent) maySendThrough(gateway string) bool {
	if p.Kind == "ListenerSet" {
		return true
	}
	return (p.Kind == "" || p.Kind == "Gateway") && p.Name == gateway && inKernelNamespace(p.Namespace)
}

func inKernelNamespace(namespace string) bool {
	return namespace == "" || namespace == KernelNamespace
}

// frontendsOf returns the frontends whose routes are of the Gateway of the kernel namespace.
func (a *AppAddresses) frontendsOf(gateway string) []ingressfrontend.FrontendID {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []ingressfrontend.FrontendID
	for key, route := range a.routes {
		if !key.Previous && route.address.Gateway.Name == gateway && inKernelNamespace(route.address.Gateway.Namespace) {
			out = append(out, key.Frontend)
		}
	}
	return out
}

// previousOf returns the frontends whose route of the previous address is of the Gateway.
func (a *AppAddresses) previousOf(gateway string) []ingressfrontend.FrontendID {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []ingressfrontend.FrontendID
	for key, route := range a.routes {
		if key.Previous && route.address.Gateway.Name == gateway && inKernelNamespace(route.address.Gateway.Namespace) {
			out = append(out, key.Frontend)
		}
	}
	return out
}

// SetStatus sets what the cluster says about the settings of the Gateway.
func (g *GatewayAuths) SetStatus(gateway string, status gatewayauth.Status) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	cur, ok := g.settings[gateway]
	if !ok {
		return fmt.Errorf("fake runtime: no settings of the Gateway %s", gateway)
	}
	cur.status = status
	g.settings[gateway] = cur
	return nil
}

// Settings returns the settings written for the Gateway, false when it has none.
func (g *GatewayAuths) Settings(gateway string) (gatewayauth.Auth, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	cur, ok := g.settings[gateway]
	return cur.auth, ok
}

// SetForeign makes the policy of the kind (SecurityPolicy, ClientTrafficPolicy) of the Gateway one
// that Backend.AI did not make.
func (g *GatewayAuths) SetForeign(gateway, kind string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.foreign[gateway] == nil {
		g.foreign[gateway] = map[string]bool{}
	}
	g.foreign[gateway][kind] = true
}

// AddRoute adds a route of the parent that Backend.AI did not make.
func (g *GatewayAuths) AddRoute(name string, parent Parent) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.routes = append(g.routes, otherRoute{name: name, parent: parent})
}

// FailNext makes the next call fail with err.
func (g *GatewayAuths) FailNext(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failNext = err
}

func (g *GatewayAuths) takeFailure() error {
	err := g.failNext
	g.failNext = nil
	return err
}

func foreignMessage(gateway string) string {
	return "a policy of the Gateway " + gateway + " is not made by Backend.AI"
}
