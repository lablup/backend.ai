package appaddress

import (
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// SessionRun is one run of a session. A restarted session has another main kernel.
type SessionRun struct {
	Session    entity.SessionID
	MainKernel entity.KernelID
}

// EndpointTarget has one of Session and Group.
type EndpointTarget struct {
	// Session has one endpoint for each session, which a restart moves to the new main kernel.
	Session *SessionRun
	Group   replicagroup.ReplicaGroupID
}

// Valid reports whether the target names one of a session and a replica group.
func (t EndpointTarget) Valid() bool {
	if t.Session != nil {
		return t.Group.IsZero() && !t.Session.Session.IsZero()
	}
	return !t.Group.IsZero()
}

// Endpoint is the point that reaches a session or a replica group.
type Endpoint struct {
	Target EndpointTarget
	// Ports has the port of each backend. A nil one is the default port of each revision, which
	// may differ between revisions.
	Ports map[ingressfrontend.BackendID]*int32
}

// Invalid says why no environment can apply the endpoint, empty when it can.
func (e Endpoint) Invalid() string {
	switch {
	case !e.Target.Valid():
		return "the endpoint has not one of a replica group and a session"
	case len(e.Ports) == 0:
		return "the endpoint has no port"
	case e.Target.Session == nil:
		return ""
	case e.Target.Session.MainKernel == (entity.KernelID{}):
		return "the session of the endpoint has no main kernel"
	}
	// A Pod of a session has no port by a name, so a backend with no port would reach nothing.
	for _, port := range e.Ports {
		if port == nil {
			return "a backend of the session has no port"
		}
	}
	return ""
}

// Route is one address, which sends to endpoints by their weights.
type Route struct {
	Key          RouteKey
	Gateway      GatewayRef
	ListenerPort int32
	Protocol     Protocol
	Hostname     string
	Backend      ingressfrontend.BackendID
	Destinations []Destination
	// AllowedOrigins are as those of Address.
	AllowedOrigins []string
}

// Invalid says why no environment can apply the route, empty when it can. The protocols differ
// between environments and are not checked.
func (r Route) Invalid() string {
	switch {
	case r.Hostname == "":
		return "the route has no hostname"
	case len(r.Destinations) == 0:
		return "the route has no destination"
	case slices.ContainsFunc(r.Destinations, func(d Destination) bool { return !d.Target.Valid() }):
		return "a destination has not one of a replica group and a session"
	case len(r.Destinations) > 1 && slices.ContainsFunc(r.Destinations, func(d Destination) bool { return d.Target.Session != nil }):
		return "a session is not the only destination of the route"
	}
	return ""
}

// RouteKey names one address. While an address changes, the new one and the previous one are two
// routes.
type RouteKey struct {
	Frontend ingressfrontend.FrontendID
	Previous bool
}

// GatewayRef is the location written when a Gateway was registered. Only the environment knows
// what it means.
type GatewayRef string

// Destination is an endpoint and its share of the requests.
type Destination struct {
	Target EndpointTarget
	Weight int32
}

// Protocol is what a route takes.
type Protocol string

// The protocols.
const (
	ProtocolHTTP Protocol = "http"
	ProtocolTCP  Protocol = "tcp"
)

// RouteReport is what an environment knows of a route.
type RouteReport struct {
	Key    RouteKey
	State  RouteState
	Reason string
}

// RouteState is the state of a route an environment reports.
type RouteState string

// The states of a route an environment reports. The first three are as those of State.
const (
	RoutePending RouteState = "pending"
	RouteApplied RouteState = "applied"
	RouteRefused RouteState = "refused"
	RouteAbsent  RouteState = "absent"
)
