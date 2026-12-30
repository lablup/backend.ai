package appaddress

import (
	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

// Address is what one ingress frontend (HTTP app) is to be written as.
type Address struct {
	Frontend ingressfrontend.FrontendID
	// Previous is the address the frontend had before the one it is moving to. It is written beside
	// the route of the frontend, which keeps it open until the new address is applied.
	Previous bool
	// Gateway is the ingress gateway of the ingress gateway group of the frontend.
	Gateway Gateway
	// Hostname is the host of the address: the subdomain and the domain of the group.
	Hostname string
	// Backend is the one of Backends the frontend sends requests to.
	Backend ingressfrontend.BackendID
	// Backends are all backends of the deployment, the ones of its other frontends included: the
	// Services are shared, so every write names all of them. Leave a backend out only after the
	// HTTPRoutes of its frontends are deleted: a write removes its port. Then write the address of
	// every other frontend of the deployment, because the number of a Service port may move.
	Backends []Backend
	// Groups are the replica groups and their ratio.
	Groups []Group
	// AllowedOrigins are the origins of the WebUI whose CORS requests, with credentials, the
	// Gateway answers, each `scheme://host[:port]`. The app answers those of another origin. Empty
	// for a frontend of a public group.
	AllowedOrigins []string
}

// Gateway is the listener of a Gateway (k8s) a route attaches to.
type Gateway struct {
	// Namespace is the namespace of the Gateway, the kernel namespace when empty.
	Namespace string
	Name      string
	// Port is the port of the listener.
	Port int32
}

// Backend is an ingress backend of a deployment.
type Backend struct {
	ID ingressfrontend.BackendID
	// Port is nil for the first port of the revision of each replica.
	Port *int32
}

// Group is a replica group of a deployment.
type Group struct {
	ID uuid.UUID
	// Weight is its share of the requests.
	Weight int32
}

// Replica is what the Pod of the main kernel of a replica is labelled with.
type Replica struct {
	// Kernel is the name of the main kernel of the replica.
	Kernel string
	Group  uuid.UUID
	// Receiving is whether the Services of the group send requests to the replica.
	Receiving bool
}

// State says how far the cluster has taken an address.
type State string

// The states of an address.
const (
	// StatePending is an address the controller has not answered for as it is now.
	StatePending State = "pending"
	// StateApplied is an address the Gateway serves.
	StateApplied State = "applied"
	// StateRefused is an address the cluster does not take.
	StateRefused State = "refused"
)

// Status is what the cluster says about an address.
type Status struct {
	State State
	// Reason says why it is not applied.
	Reason string
}

// Reply is the reply of a request that writes. A rejected one is not repeated.
type Reply struct {
	Rejected bool
	Code     string
	Message  string
}
