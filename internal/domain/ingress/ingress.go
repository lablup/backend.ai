package ingress

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Type is the entity type of an ingress.
func Type() entity.Type { return ingress.Kind{}.Type() }

// Ingress is an ingress as the layers exchange it: the place one cluster takes the app requests
// of one group.
type Ingress struct {
	ID                     ingress.IngressID
	IngressGroupID         ingressgroup.IngressGroupID
	ExecutionEnvironmentID entity.ExecutionEnvironmentID
	Kind                   entityext.Name
	Settings               entityext.Settings
	// Gateway is the Gateway of a KindKubernetes ingress, and nil for a kind without one.
	Gateway   *Gateway
	CreatedAt time.Time
	UpdatedAt time.Time
}
