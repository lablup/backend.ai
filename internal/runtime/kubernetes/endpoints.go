package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/lablup/backend.ai/internal/domain/appaddress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// Addresses is the runtime of the app addresses with the endpoint and the route apart. Get it
// from Runtime.Addresses. An endpoint is a Service and a route an HTTPRoute.
type Addresses struct{ rt *Runtime }

// Addresses is the runtime of the endpoints and the routes.
func (r *Runtime) Addresses() *Addresses { return &Addresses{rt: r} }

// ApplyEndpoint writes the Service of the session or of the replica group, which records the
// number of its port of each backend. A number given stays when other backends are added or left
// out.
func (a *Addresses) ApplyEndpoint(ctx context.Context, e appaddress.Endpoint) (appaddress.Reply, error) {
	return appReply(a.applyEndpoint(ctx, e))
}

func (a *Addresses) applyEndpoint(ctx context.Context, e appaddress.Endpoint) error {
	// A runtime that cannot write an HTTPRoute writes no Service for one.
	if a.rt.opts.DynamicClient == nil {
		return ErrNoDynamicClient
	}
	if message := e.Invalid(); message != "" {
		return rejected(CodeInvalid, message)
	}
	backends := make([]appaddress.Backend, 0, len(e.Ports))
	for id, port := range e.Ports {
		backends = append(backends, appaddress.Backend{ID: id, Port: port})
	}
	return a.rt.writeAppService(ctx, serviceOf(e.Target), backends)
}

// serviceOf is the Service of the target.
func serviceOf(t appaddress.EndpointTarget) appServiceOf {
	if s := t.Session; s != nil {
		return sessionService(s.Session, s.MainKernel)
	}
	return groupService(t.Group)
}

// DeleteEndpoint deletes the Service of the target. An absent one is success, and one that
// Backend.AI did not make is left.
func (a *Addresses) DeleteEndpoint(ctx context.Context, t appaddress.EndpointTarget) error {
	if !t.Valid() {
		return rejected(CodeInvalid, "the target has not one of a replica group and a session")
	}
	services := a.rt.client.CoreV1().Services(a.rt.opts.Namespace)
	of := serviceOf(t)
	return removeMade[*corev1.Service](ctx, a.rt.limit, services, &metav1.ObjectMeta{Name: of.name, Labels: of.labels})
}

// ApplyRoute writes the HTTPRoute alone. The Service of each destination must record a port of
// the backend, which is an error to retry until then.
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
	backends := make([]routeBackend, 0, len(r.Destinations))
	for _, d := range r.Destinations {
		of := serviceOf(d.Target)
		port, err := a.portOf(ctx, of, r.Backend)
		if err != nil {
			return err
		}
		backends = append(backends, routeBackend{service: of.name, port: port, weight: d.Weight})
	}
	return a.rt.writeAppRoute(ctx, a.rt.httpRoute(routeOf{
		frontend: r.Key.Frontend, previous: r.Key.Previous, gateway: gateway,
		hostname: r.Hostname, origins: r.AllowedOrigins, backends: backends,
	}))
}

// portOf is the number the Service records for the backend. It returns an error unless the
// Service has that port.
func (a *Addresses) portOf(ctx context.Context, of appServiceOf, backend ingressfrontend.BackendID) (int32, error) {
	services := a.rt.client.CoreV1().Services(a.rt.opts.Namespace)
	cur, found, err := find[*corev1.Service](ctx, a.rt.limit, services, of.name)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("the Service %s is not there yet", of.name)
	}
	if !madeAs(cur, &metav1.ObjectMeta{Labels: of.labels}) {
		return 0, foreignObject(of.name)
	}
	port, ok := recordedPorts(cur)[backend.String()]
	if !ok || !slices.ContainsFunc(cur.Spec.Ports, func(p corev1.ServicePort) bool { return p.Port == port }) {
		return 0, fmt.Errorf("the Service %s does not have the port of the backend %s yet", of.name, backend)
	}
	return port, nil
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

// ObserveRoutes reads whether the Gateway serves each HTTPRoute: Envoy Gateway accepted it and
// resolved its backends, for its parent of now and at its generation. Whether the ext_authz
// settings apply to it is not part of the answer. A route that is not there is absent. It fails with ErrNotSynced until the cache is synchronized.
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
