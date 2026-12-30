package deployment

import (
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// RevisionPorts are the ports of a revision as the route rules read them.
type RevisionPorts struct {
	Ports []Port
	// NamesModel reports a revision that names a runtime variant.
	NamesModel bool
}

// PortPending reports a model revision whose ports are not filled yet: the route keeps the
// port it had, and the rules that need ports do not apply to it.
func (r RevisionPorts) PortPending() bool { return r.NamesModel && len(r.Ports) == 0 }

// Has reports whether port is one of the ports.
func (r RevisionPorts) Has(port int32) bool {
	return slices.ContainsFunc(r.Ports, func(p Port) bool { return p.Port == port })
}

// Routable reports a revision that has a route: one with ports, or one whose ports are pending.
func (r RevisionPorts) Routable() bool { return len(r.Ports) > 0 || r.PortPending() }

// RoutePort returns the port of a replica of the revision that takes the traffic, chosen when
// the revision has it and the first port otherwise. Only a revision activated before its ports
// were filled lacks the chosen port: every other activation without it is refused. A nil port
// with served true is a port not known yet; served is false for a revision with no port.
func (r RevisionPorts) RoutePort(chosen *int32) (port *Port, served bool) {
	switch {
	case r.PortPending():
		return nil, true
	case len(r.Ports) == 0:
		return nil, false
	case chosen != nil:
		if i := slices.IndexFunc(r.Ports, func(p Port) bool { return p.Port == *chosen }); i >= 0 {
			return &r.Ports[i], true
		}
	}
	return &r.Ports[0], true
}

// Addressable reports whether the route of the revision on chosen can have an ingress address:
// its port is HTTP, or is not known yet.
func (r RevisionPorts) Addressable(chosen *int32) bool {
	port, served := r.RoutePort(chosen)
	return served && (port == nil || port.Protocol == PortHTTP || port.Protocol == PortPreopen)
}

// CheckRouteProtocol refuses as invalid input a deployment that would be open to the public on a
// port that is not HTTP. s holds the settings the deployment would have.
func CheckRouteProtocol(op errcode.Operation, s RouteSettings, serving []RevisionPorts) error {
	for _, r := range serving {
		if s.OpenToPublic && r.Routable() && !r.Addressable(s.Port) {
			return invalid(op, "a deployment whose route port is not HTTP cannot be open to the public")
		}
	}
	return nil
}

// CheckAddressedPort refuses as invalid input the port a deployment with an ingress address
// would send to when serving, the revisions that are active, have it as a port that is not HTTP.
func CheckAddressedPort(op errcode.Operation, port *int32, serving []RevisionPorts) error {
	for _, r := range serving {
		if r.Routable() && !r.Addressable(port) {
			return invalid(op, "a deployment with an ingress frontend takes an HTTP route port")
		}
	}
	return nil
}

// CheckFirstPort refuses as invalid input an ingress of the first port when a revision of
// serving, the active ones, has no port it can take.
func CheckFirstPort(op errcode.Operation, serving []RevisionPorts) error {
	for _, r := range serving {
		if !r.Routable() {
			return invalid(op, "the active revision has no port for the ingress")
		}
	}
	return CheckAddressedPort(op, nil, serving)
}

// CheckFrontendPort refuses as invalid input the port a new ingress frontend would send to when
// a revision of serving, the active ones, does not have it as an HTTP port. With no active
// revision every port is taken.
func CheckFrontendPort(op errcode.Operation, port int32, serving []RevisionPorts) error {
	for _, r := range serving {
		if !r.Has(port) {
			return invalid(op, fmt.Sprintf("targetPort %d is not a port of the active revision", port))
		}
	}
	return CheckAddressedPort(op, &port, serving)
}

// RouteSettings are the settings of a deployment that need a port.
type RouteSettings struct {
	OpenToPublic bool
	Port         *int32
}

// CheckRouteRequest refuses as invalid input a request to open the deployment or to choose a
// port that serving, the revisions that are active, cannot take. s holds what the request
// sets: OpenToPublic false and a nil Port ask nothing.
func CheckRouteRequest(op errcode.Operation, s RouteSettings, serving []RevisionPorts) error {
	for _, r := range serving {
		if s.Port != nil && !r.Has(*s.Port) {
			return invalid(op, fmt.Sprintf("routePort %d is not a port of the active revision", *s.Port))
		}
		if s.OpenToPublic && !r.Routable() {
			return invalid(op, "a deployment whose active revision has no ports cannot be open to the public")
		}
	}
	return nil
}

// Activation is the activation of the revision next on a deployment with the settings Route and
// the served revisions Serving.
type Activation struct {
	Route   RouteSettings
	Serving []RevisionPorts
	Next    RevisionPorts
}

// Check returns a conflict for a revision that the route of the deployment cannot take. A
// revision whose ports are pending is always taken.
func (a Activation) Check(op errcode.Operation) error {
	if a.Next.PortPending() {
		return nil
	}
	if p := a.Route.Port; p != nil && !a.Next.Has(*p) {
		return Conflict(op, fmt.Sprintf("the revision has no port %d, which the route opens", *p))
	}
	routed := a.Route.OpenToPublic || a.Route.Port != nil || slices.ContainsFunc(a.Serving, RevisionPorts.Routable)
	if len(a.Next.Ports) == 0 && routed {
		return Conflict(op, "the deployment has a route and the revision has no ports")
	}
	return nil
}
