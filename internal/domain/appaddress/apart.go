package appaddress

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
)

// Endpoints are the points the route of the address sends to: the one of the session, or one for
// each replica group. Each has every backend of the address.
func (a Address) Endpoints() []Endpoint {
	ports := make(map[ingressfrontend.BackendID]*int32, len(a.Backends))
	for _, b := range a.Backends {
		ports[b.ID] = b.Port
	}
	destinations := a.destinations()
	out := make([]Endpoint, 0, len(destinations))
	for _, d := range destinations {
		out = append(out, Endpoint{Target: d.Target, Ports: ports})
	}
	return out
}

// Route is the route of the address. Its GatewayRef is `<namespace>/<name>`.
func (a Address) Route() Route {
	return Route{
		Key:     RouteKey{Frontend: a.Frontend, Previous: a.Previous},
		Gateway: GatewayRef(a.Gateway.Namespace + "/" + a.Gateway.Name), ListenerPort: a.Gateway.Port,
		Protocol: ProtocolHTTP, Hostname: a.Hostname, Backend: a.Backend,
		Destinations: a.destinations(), AllowedOrigins: a.AllowedOrigins,
	}
}

// destinations are the session, whose endpoint rejects a Kernel that is not a kernel id as one
// with no main kernel, or the replica groups in their ratio.
func (a Address) destinations() []Destination {
	var out []Destination
	if s := a.Session; s != nil {
		// A Kernel that does not parse is the zero id.
		kernel, _ := uuid.Parse(s.Kernel)
		run := &SessionRun{Session: s.ID, MainKernel: entity.NewFieldID[entity.KernelKind](kernel)}
		out = append(out, Destination{Target: EndpointTarget{Session: run}, Weight: 1})
	}
	for _, g := range a.Groups {
		target := EndpointTarget{Group: entity.NewID[replicagroup.ReplicaGroupKind](g.ID)}
		out = append(out, Destination{Target: target, Weight: g.Weight})
	}
	return out
}
