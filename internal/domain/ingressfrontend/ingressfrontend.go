package ingressfrontend

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
)

// Backend is what takes the requests of an address: one app of a session or one port of a
// deployment.
type Backend struct {
	ID ingressfrontend.BackendID
	// Target is the session or the deployment.
	Target entity.RuntimeID
	// AppName is the app of a session, and nil for a deployment.
	AppName *string
	// Port is the port of a deployment. Nil is the first port of the revision, and it is nil for
	// a session.
	Port *int
}

// State is how far the worker has written the address of a frontend.
type State string

// The states.
const (
	StatePending   State = "pending"
	StateApplied   State = "applied"
	StateFailed    State = "failed"
	StateReleasing State = "releasing"
)

// Address is the name and port of a frontend under the domain of a group.
type Address struct {
	IngressGatewayGroupID ingressgatewaygroup.IngressGatewayGroupID
	Subdomain             string
	Port                  int
}

// Frontend is one address a user reaches: a backend published through an ingress gateway group.
type Frontend struct {
	ID        ingressfrontend.FrontendID
	BackendID ingressfrontend.BackendID
	Address   Address
	// Previous is the address the frontend keeps until the worker closes it, and nil when there
	// is none.
	Previous *Address
	// URL is the address the worker wrote, and nil when it wrote none.
	URL           *string
	State         State
	FailureReason *string
	ChangedAt     time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}
