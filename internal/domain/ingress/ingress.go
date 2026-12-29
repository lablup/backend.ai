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

// KindKubernetes is the kind of an ingress that is a Gateway of a Kubernetes cluster.
const KindKubernetes entityext.Name = "kubernetes"

// Ingress is an ingress as the layers exchange it: the place one cluster takes the app requests
// of one group.
type Ingress struct {
	ID                     ingress.IngressID
	IngressGroupID         ingressgroup.IngressGroupID
	ExecutionEnvironmentID entity.ExecutionEnvironmentID
	Kind                   entityext.Name
	Settings               entityext.Settings
	CreatedAt              time.Time
	UpdatedAt              time.Time
}
