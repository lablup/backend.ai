// Package ingressgatewaygroup holds the entity kind and the ID of an ingress gateway group.
package ingressgatewaygroup

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of an ingress gateway group.
type Kind struct{}

// Type returns "ingress_gateway_group".
func (Kind) Type() entity.Type { return "ingress_gateway_group" }

// IngressGatewayGroupID identifies an ingress gateway group.
type IngressGatewayGroupID = entity.ID[Kind]
