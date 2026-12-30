// Package ingressgateway holds the entity kind and the ID of an ingress gateway.
package ingressgateway

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of an ingress gateway.
type Kind struct{}

// Type returns "ingress_gateway".
func (Kind) Type() entity.Type { return "ingress_gateway" }

// IngressGatewayID identifies an ingress gateway.
type IngressGatewayID = entity.ID[Kind]
