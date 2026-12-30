package ingressgatewaygroup

import (
	"net/netip"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
)

// Type is the entity type of an ingress gateway group.
func Type() entity.Type { return ingressgatewaygroup.Kind{}.Type() }

// Purpose is how the requests of the apps of a group are admitted. It does not change after the
// create.
type Purpose string

// The purposes.
const (
	PurposePublic        Purpose = "public"
	PurposeAuthenticated Purpose = "authenticated"
)

// Network is the network the addresses of a group are reached from.
type Network string

// The networks.
const (
	NetworkExternal Network = "external"
	NetworkInternal Network = "internal"
)

// PortPool is the ports a frontend of the group may name, by the protocol of their listener.
type PortPool struct {
	HTTPS []int
	TCP   []int
}

// IngressGatewayGroup is an ingress gateway group as the layers exchange it. At most one group of each purpose
// is the default.
type IngressGatewayGroup struct {
	ID      ingressgatewaygroup.IngressGatewayGroupID
	Name    string
	Purpose Purpose
	Network Network
	// WildcardDomain is the domain the addresses of the group are under, without `*.`. It is
	// nil until it is set, and no address is made while it is.
	WildcardDomain *string
	Ports          PortPool
	// AllowedClientIPs is the client networks the group admits. Empty admits every address.
	AllowedClientIPs []netip.Prefix
	IsDefault        bool
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// PurposeOf is the purpose of the default group of a deployment that is open to the public or
// not.
func PurposeOf(openToPublic bool) Purpose {
	if openToPublic {
		return PurposePublic
	}
	return PurposeAuthenticated
}
