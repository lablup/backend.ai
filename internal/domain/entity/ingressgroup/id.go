// Package ingressgroup holds the entity kind and the ID of an ingress group.
package ingressgroup

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of an ingress group.
type Kind struct{}

// Type returns "ingress_group".
func (Kind) Type() entity.Type { return "ingress_group" }

// IngressGroupID identifies an ingress group.
type IngressGroupID = entity.ID[Kind]
