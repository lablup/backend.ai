// Package ingressapi holds the operations of the ingress the REST handler and the GraphQL
// resolver call.
package ingressapi

import (
	"github.com/lablup/backend.ai/internal/domain/capability"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/ingress"
)

// Ops are the operations of the ingress the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[ingress.CreateInput, ingress.Ingress]
	capability.Getter[ingressid.IngressID, ingress.Ingress]
}
