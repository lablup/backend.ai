// Package ingress holds the entity kind and the ID of an ingress, the unit that opens one app
// of a session or a deployment (BEP-1092).
package ingress

import "github.com/lablup/backend.ai/internal/domain/entity"

// Kind is the entity kind of an ingress.
type Kind struct{}

// Type returns "ingress".
func (Kind) Type() entity.Type { return "ingress" }

// IngressID identifies an ingress.
type IngressID = entity.ID[Kind]
