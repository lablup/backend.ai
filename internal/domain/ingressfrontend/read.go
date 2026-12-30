package ingressfrontend

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// GroupPurpose is the purpose of the ingress gateway group of a frontend.
type GroupPurpose string

// The purposes.
const (
	GroupPurposePublic        GroupPurpose = "public"
	GroupPurposeAuthenticated GroupPurpose = "authenticated"
)

// GroupNetwork is the network of the ingress gateway group of a frontend.
type GroupNetwork string

// The networks.
const (
	GroupNetworkExternal GroupNetwork = "external"
	GroupNetworkInternal GroupNetwork = "internal"
)

// Group is what a frontend shows of its ingress gateway group. A reader of the target gets it without
// the READ of the group.
type Group struct {
	ID      ingressgatewaygroup.IngressGatewayGroupID
	Name    string
	Purpose GroupPurpose
	Network GroupNetwork
}

// FrontendInfo is a frontend as the reader of its target gets it. It holds no previous address.
type FrontendInfo struct {
	ID ingressfrontend.FrontendID
	// Target is the session or the deployment of the backend.
	Target entity.RuntimeID
	// AppName is the app of a session, and nil for a deployment.
	AppName *string
	// TargetPort is the port of a deployment that takes the requests. Nil is the first port of
	// the revision, and it is nil for a session.
	TargetPort *int
	Group      Group
	Subdomain  string
	Port       int
	// URL is the address the worker wrote, and nil when it wrote none.
	URL           *string
	State         State
	FailureReason *string
	ChangedAt     time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// PortEnforcement is what a write does when another frontend holds the port asked for.
type PortEnforcement string

// The enforcements.
const (
	// PortStrict refuses the write.
	PortStrict PortEnforcement = "strict"
	// PortPreferred takes a free port of the pool.
	PortPreferred PortEnforcement = "preferred"
)

// CreateInput is a new frontend of a deployment.
type CreateInput struct {
	DeploymentID entity.DeploymentID
	GroupID      ingressgatewaygroup.IngressGatewayGroupID
	// TargetPort is the port of the deployment that takes the requests.
	TargetPort int
	// Subdomain is the name. Nil assigns the id of the frontend without `-`.
	Subdomain *string
	// Port is the port of the address. Nil is DefaultHTTPSPort.
	Port *int
	// Enforcement is strict when empty.
	Enforcement PortEnforcement
}

// UpdateInput is a change of the name and port of a frontend of a deployment.
type UpdateInput struct {
	ID ingressfrontend.FrontendID
	// Subdomain and Port are the new name and port. Nil keeps the current one.
	Subdomain *string
	Port      *int
	// Enforcement is strict when empty.
	Enforcement PortEnforcement
}

// Filter is the filter of a frontend search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	ID                    *query.UUIDFilter
	IngressGatewayGroupID *query.UUIDFilter
	State                 *query.EnumFilter[State]
	Subdomain             *query.StringFilter
	Port                  *query.IntFilter
	CreatedAt             *query.TimeFilter
	// EntityType is the type of the target, `session` or `deployment`.
	EntityType                 *query.StringFilter
	IngressGatewayGroupPurpose *query.EnumFilter[GroupPurpose]

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field a frontend search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderSubdomain
	OrderPort
	OrderState
)

// SearchInput is the input of a frontend search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}
