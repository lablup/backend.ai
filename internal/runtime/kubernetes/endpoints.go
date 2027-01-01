package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
)

// Addresses is the runtime of the app addresses with the endpoint and the route apart. Get it
// from Runtime.Addresses. An endpoint is a Service and a route an HTTPRoute, made as
// ApplyAppAddress makes them.
type Addresses struct{ rt *Runtime }

// Addresses is the runtime of the endpoints and the routes.
func (r *Runtime) Addresses() *Addresses { return &Addresses{rt: r} }

// ApplyEndpoint writes the Service of the session or of the replica group. It rejects two
// backends that would take one Service port number: a route finds the port of its backend by the
// number its id gives.
func (a *Addresses) ApplyEndpoint(ctx context.Context, e appaddress.Endpoint) (appaddress.Reply, error) {
	return appReply(a.applyEndpoint(ctx, e))
}

func (a *Addresses) applyEndpoint(ctx context.Context, e appaddress.Endpoint) error {
	if message := e.Invalid(); message != "" {
		return rejected(CodeInvalid, message)
	}
	backends := make([]appaddress.Backend, 0, len(e.Ports))
	for id, port := range e.Ports {
		backends = append(backends, appaddress.Backend{ID: id, Port: port})
	}
	for id, number := range servicePorts(backends) {
		if number != portNumber(id) {
			return rejected(CodeInvalid, "two backends of the endpoint take one Service port number")
		}
	}
	return a.rt.writeAppService(ctx, a.service(e.Target, backends))
}

// service is the Service of the target with the backends.
func (a *Addresses) service(t appaddress.EndpointTarget, backends []appaddress.Backend) *corev1.Service {
	if s := t.Session; s != nil {
		return a.rt.sessionService(appaddress.Session{ID: s.Session, Kernel: s.MainKernel.String()}, backends)
	}
	return a.rt.groupService(appaddress.Group{ID: t.Group.UUID()}, backends)
}

// DeleteEndpoint deletes the Service of the target. An absent one is success, and one that
// Backend.AI did not make is left.
func (a *Addresses) DeleteEndpoint(ctx context.Context, t appaddress.EndpointTarget) error {
	if !t.Valid() {
		return rejected(CodeInvalid, "the target has not one of a replica group and a session")
	}
	services := a.rt.client.CoreV1().Services(a.rt.opts.Namespace)
	return removeMade[*corev1.Service](ctx, a.rt.limit, services, a.service(t, nil))
}

// ApplyRoute writes the HTTPRoute alone. Each destination must have the Service port of the
// backend, which is an error to retry until then.
func (a *Addresses) ApplyRoute(ctx context.Context, r appaddress.Route) (appaddress.Reply, error) {
	return appReply(a.applyRoute(ctx, r))
}

func (a *Addresses) applyRoute(ctx context.Context, r appaddress.Route) error {
	if a.rt.opts.DynamicClient == nil {
		return ErrNoDynamicClient
	}
	if message := r.Invalid(); message != "" {
		return rejected(CodeInvalid, message)
	}
	if r.Protocol != appaddress.ProtocolHTTP {
		return rejected(CodeInvalid, fmt.Sprintf("the protocol %q is not supported", r.Protocol))
	}
	gateway, ok := gatewayOf(r.Gateway)
	if !ok {
		return rejected(CodeInvalid, "the Gateway is not <namespace>/<name>")
	}
	gateway.Port = r.ListenerPort
	port := portNumber(r.Backend)
	backends := make([]routeBackend, 0, len(r.Destinations))
	for _, d := range r.Destinations {
		want := a.service(d.Target, nil)
		if err := a.servesPort(ctx, want, port); err != nil {
			return err
		}
		backends = append(backends, routeBackend{service: want.Name, weight: d.Weight})
	}
	return a.rt.writeAppRoute(ctx, a.rt.httpRoute(routeOf{
		frontend: r.Key.Frontend, previous: r.Key.Previous, gateway: gateway,
		hostname: r.Hostname, origins: r.AllowedOrigins, backends: backends,
	}, port))
}

// servesPort returns an error unless the Service of the name of want has the port.
func (a *Addresses) servesPort(ctx context.Context, want *corev1.Service, port int32) error {
	services := a.rt.client.CoreV1().Services(a.rt.opts.Namespace)
	cur, found, err := find[*corev1.Service](ctx, a.rt.limit, services, want.Name)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("the Service %s is not there yet", want.Name)
	}
	if !madeAs(cur, want) {
		return foreignObject(want.Name)
	}
	if !slices.ContainsFunc(cur.Spec.Ports, func(p corev1.ServicePort) bool { return p.Port == port }) {
		return fmt.Errorf("the Service %s does not have the port %d yet", want.Name, port)
	}
	return nil
}

// gatewayOf reads a GatewayRef of Kubernetes, <namespace>/<name>. An empty namespace is the
// kernel namespace.
func gatewayOf(ref appaddress.GatewayRef) (appaddress.Gateway, bool) {
	namespace, name, ok := strings.Cut(string(ref), "/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return appaddress.Gateway{}, false
	}
	return appaddress.Gateway{Namespace: namespace, Name: name}, true
}

// DeleteRoute deletes the HTTPRoute of the key. An absent one is success, and one that
// Backend.AI did not make is left.
func (a *Addresses) DeleteRoute(ctx context.Context, route appaddress.RouteKey) error {
	return a.rt.deleteRoute(ctx, a.rt.addressRouteMeta(route.Frontend, route.Previous))
}

// ObserveRoutes reads the status of each HTTPRoute as ObserveAppAddress does, but absent for one
// that is not there. It fails with ErrNotSynced until the cache is synchronized.
func (a *Addresses) ObserveRoutes(ctx context.Context, routes []appaddress.RouteKey) ([]appaddress.RouteReport, error) {
	if _, err := a.rt.cache.view(); err != nil {
		return nil, err
	}
	if a.rt.opts.DynamicClient == nil {
		return nil, ErrNoDynamicClient
	}
	out := make([]appaddress.RouteReport, 0, len(routes))
	for _, key := range routes {
		status, found, err := a.rt.observeRoute(ctx, a.rt.addressRouteMeta(key.Frontend, key.Previous))
		if err != nil {
			return nil, err
		}
		report := appaddress.RouteReport{Key: key, State: appaddress.RouteAbsent}
		if found {
			report.State, report.Reason = appaddress.RouteState(status.State), status.Reason
		}
		out = append(out, report)
	}
	return out, nil
}
