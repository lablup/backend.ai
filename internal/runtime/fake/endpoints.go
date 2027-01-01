package fake

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// ApplyEndpoint records the Service of the replica group or of the session.
func (a *AppAddresses) ApplyEndpoint(_ context.Context, e appaddress.Endpoint) (appaddress.Reply, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return appaddress.Reply{}, err
	}
	if message := e.Invalid(); message != "" {
		return invalidApp(message), nil
	}
	backends := make([]appaddress.Backend, 0, len(e.Ports))
	for _, id := range slices.SortedFunc(maps.Keys(e.Ports), compareBackends) {
		backends = append(backends, appaddress.Backend{ID: id, Port: e.Ports[id]})
	}
	backends = cloneBackends(backends)
	if s := e.Target.Session; s != nil {
		a.sessions[s.Session] = SessionService{Kernel: s.MainKernel.String(), Backends: backends}
		return appaddress.Reply{}, nil
	}
	a.services[e.Target.Group.String()] = backends
	return appaddress.Reply{}, nil
}

// DeleteEndpoint forgets the Service of the target.
func (a *AppAddresses) DeleteEndpoint(_ context.Context, t appaddress.EndpointTarget) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return err
	}
	if !t.Valid() {
		return fmt.Errorf("fake runtime: the target has not one of a replica group and a session")
	}
	if t.Session != nil {
		delete(a.sessions, t.Session.Session)
		return nil
	}
	delete(a.services, t.Group.String())
	return nil
}

// ApplyRoute records the route as the address Address or PreviousAddress returns, which has no
// Backends. A route that changes is pending again.
func (a *AppAddresses) ApplyRoute(_ context.Context, r appaddress.Route) (appaddress.Reply, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return appaddress.Reply{}, err
	}
	if message := r.Invalid(); message != "" {
		return invalidApp(message), nil
	}
	if r.Protocol != appaddress.ProtocolHTTP {
		return invalidApp("the protocol " + string(r.Protocol) + " is not supported"), nil
	}
	namespace, name, ok := strings.Cut(string(r.Gateway), "/")
	if !ok || name == "" {
		return invalidApp("the Gateway is not <namespace>/<name>"), nil
	}
	address := appaddress.Address{
		Frontend: r.Key.Frontend, Previous: r.Key.Previous, Hostname: r.Hostname, Backend: r.Backend,
		Gateway:        appaddress.Gateway{Namespace: namespace, Name: name, Port: r.ListenerPort},
		AllowedOrigins: slices.Clone(r.AllowedOrigins),
	}
	for _, d := range r.Destinations {
		if s := d.Target.Session; s != nil {
			address.Session = &appaddress.Session{ID: s.Session, Kernel: s.MainKernel.String()}
			continue
		}
		address.Groups = append(address.Groups, appaddress.Group{ID: d.Target.Group.UUID(), Weight: d.Weight})
	}
	if !a.served(address) {
		return appaddress.Reply{}, fmt.Errorf("an endpoint has no port of the backend %s yet", r.Backend)
	}
	if r.Key.Previous {
		if cur, ok := a.previous[r.Key.Frontend]; !ok || !sameRoute(cur, address) {
			delete(a.previousStatus, r.Key.Frontend)
		}
		a.previous[r.Key.Frontend] = address
		return appaddress.Reply{}, nil
	}
	status := appaddress.Status{State: appaddress.StatePending, Reason: "not accepted yet"}
	if cur, ok := a.routes[r.Key.Frontend]; ok && sameRoute(cur.address, address) {
		status = cur.status
	}
	a.routes[r.Key.Frontend] = appRoute{address: address, status: status}
	return appaddress.Reply{}, nil
}

// DeleteRoute forgets the route of the key.
func (a *AppAddresses) DeleteRoute(_ context.Context, route appaddress.RouteKey) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return err
	}
	if route.Previous {
		delete(a.previous, route.Frontend)
		delete(a.previousStatus, route.Frontend)
		return nil
	}
	delete(a.routes, route.Frontend)
	return nil
}

// ObserveRoutes returns the status of each route as ObserveAppAddress does, but absent for one
// that is not there.
func (a *AppAddresses) ObserveRoutes(_ context.Context, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.takeFailure(); err != nil {
		return nil, err
	}
	out := make([]appaddress.RouteReport, 0, len(routes))
	for _, key := range routes {
		address, status, ok := a.route(key)
		switch {
		case !ok:
			out = append(out, appaddress.RouteReport{Key: key, State: appaddress.RouteAbsent})
			continue
		case status.State == appaddress.StateApplied && !a.served(address):
			status = appaddress.Status{State: appaddress.StateRefused, Reason: "a Service has no port of the backend"}
		}
		out = append(out, appaddress.RouteReport{Key: key, State: appaddress.RouteState(status.State), Reason: status.Reason})
	}
	return out, nil
}

// SetRouteStatus is SetStatus for the route of the key, one of a previous address too.
func (a *AppAddresses) SetRouteStatus(key appaddress.RouteKey, status appaddress.Status) error {
	if !key.Previous {
		return a.SetStatus(key.Frontend, status)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.previous[key.Frontend]; !ok {
		return fmt.Errorf("fake runtime: no previous route of the frontend %s", key.Frontend)
	}
	a.previousStatus[key.Frontend] = status
	return nil
}

// route returns what is recorded for the key, false when there is no route.
func (a *AppAddresses) route(key appaddress.RouteKey) (appaddress.Address, appaddress.Status, bool) {
	if !key.Previous {
		cur, ok := a.routes[key.Frontend]
		return cur.address, cur.status, ok
	}
	address, ok := a.previous[key.Frontend]
	status, set := a.previousStatus[key.Frontend]
	if !set {
		status = appaddress.Status{State: appaddress.StatePending, Reason: "not accepted yet"}
	}
	return address, status, ok
}

func compareBackends(a, b ingressfrontend.BackendID) int {
	return strings.Compare(a.String(), b.String())
}
