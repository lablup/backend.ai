package ingressgateway

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Type is the entity type of an ingress gateway.
func Type() entity.Type { return ingressgateway.Kind{}.Type() }

// Ingress gateway is an ingress gateway as the layers exchange it: the place one cluster takes the app requests
// of one group.
type IngressGateway struct {
	ID                     ingressgateway.IngressGatewayID
	IngressGatewayGroupID  ingressgatewaygroup.IngressGatewayGroupID
	ExecutionEnvironmentID entity.ExecutionEnvironmentID
	Kind                   entityext.Name
	Settings               entityext.Settings
	// Gateway is the Gateway of a KindKubernetes ingress gateway, and nil for a kind without one.
	Gateway *Gateway
	// Auth is the ext_authz settings of the Gateway of an authenticated ingress gateway, and nil for a
	// public one.
	Auth      *AuthStatus
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AuthState is how far the Gateway of an ingress gateway checks its requests with ext_authz.
type AuthState string

// The states hold the values the worker saves (domain/gatewayauth.State).
const (
	// AuthPending is for settings the Gateway does not apply yet.
	AuthPending AuthState = "pending"
	// AuthApplied is for settings the Gateway applies.
	AuthApplied AuthState = "applied"
	// AuthFailed is for settings that could not be written.
	AuthFailed AuthState = "failed"
)

// AuthStatus is the state of the ext_authz settings of the Gateway of an ingress gateway.
type AuthStatus struct {
	State AuthState
	// Reason says why the settings are not applied, empty with none to give.
	Reason string
}
