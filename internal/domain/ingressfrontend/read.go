package ingressfrontend

import (
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// Group is what a frontend shows of its ingress gateway group. A reader of the ingress gets it
// without the READ of the group.
type Group struct {
	ID      ingressgatewaygroup.IngressGatewayGroupID
	Name    string
	Purpose GroupPurpose
	Network GroupNetwork
}

// Ingress is an ingress as its reader gets it: the app or the port it opens and its addresses.
type Ingress struct {
	ID ingress.IngressID
	// Target is the session or the deployment of the backend.
	Target entity.RuntimeID
	// AppName and TargetPort are those of the backend, as in FrontendInfo.
	AppName    *string
	TargetPort *int
	// Frontends are its frontends, releasing ones included, the newest first. It is empty once
	// every address was released.
	Frontends []FrontendInfo
}

// Gateway is the ingress gateway a frontend uses. A reader of the ingress gets these values
// without the READ of the ingress gateway, and nothing else of it.
type Gateway struct {
	ID   ingressgateway.IngressGatewayID
	Kind string
	// EnvironmentID is the cluster of the ingress gateway.
	EnvironmentID entity.ExecutionEnvironmentID
}

// PreviousAddress is the address a frontend being replaced keeps open. Its URL is that of the
// frontend until the new address is applied.
type PreviousAddress struct {
	Address
	GroupName string
	Purpose   GroupPurpose
}

// FrontendInfo is a frontend as the reader of its ingress gets it.
type FrontendInfo struct {
	ID        ingressfrontend.FrontendID
	IngressID ingress.IngressID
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
	// Gateway is nil when the cluster of the target has no ingress gateway of the group.
	Gateway *Gateway
	// Previous is nil when no previous address is open.
	Previous *PreviousAddress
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

// CreateInput is a new frontend of an ingress of a session or a deployment.
type CreateInput struct {
	IngressID ingress.IngressID
	GroupID   ingressgatewaygroup.IngressGatewayGroupID
	// Subdomain is the name. Nil assigns the id of the frontend without `-`.
	Subdomain *string
	// Port is the port of the address. Nil is DefaultHTTPSPort.
	Port *int
	// Enforcement is strict when empty.
	Enforcement PortEnforcement
}

// CreateIngressInput is a new ingress of a deployment with its frontends.
type CreateIngressInput struct {
	DeploymentID entity.DeploymentID
	// TargetPort is the port of the deployment that takes the requests. Nil is the first port of
	// the revision.
	TargetPort *int
	// Frontends are its addresses, at least one and each in a group of its own. Their IngressID
	// is not read.
	Frontends []CreateInput
}

// CreateSessionIngressInput is a new ingress of an app of a session.
type CreateSessionIngressInput struct {
	SessionID entity.SessionID
	AppName   string
	// Frontends are its addresses, each in a group of its own. Nil is one in the group saved for
	// the app, or in the default authenticated group when none is saved. Their IngressID is not
	// read.
	Frontends []CreateInput
}

// UpdateInput is a change of the name and port of a frontend of a session or a deployment.
type UpdateInput struct {
	ID ingressfrontend.FrontendID
	// Subdomain and Port are the new name and port. Nil keeps the current one.
	Subdomain *string
	Port      *int
	// Enforcement is strict when empty.
	Enforcement PortEnforcement
}

// MoveInput is a move of a frontend of a session or a deployment to another ingress gateway group.
type MoveInput struct {
	ID      ingressfrontend.FrontendID
	GroupID ingressgatewaygroup.IngressGatewayGroupID
	// Subdomain and Port are the name and port in the new group. Nil keeps the current one.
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

// maxBulkIngresses is the most ingresses a bulk get names.
const maxBulkIngresses = 100

// ValidateBulkIngressIDs refuses as invalid input no id, more than 100 and an id twice.
func ValidateBulkIngressIDs(op errcode.Operation, ids []ingress.IngressID) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(ingress.Kind{}.Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	if len(ids) == 0 || len(ids) > maxBulkIngresses {
		return invalid(fmt.Sprintf("name 1 to %d ingresses", maxBulkIngresses))
	}
	seen := make(map[ingress.IngressID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return invalid(fmt.Sprintf("ingress %s is named twice", id))
		}
		seen[id] = true
	}
	return nil
}
