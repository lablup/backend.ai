package ingressgateway

import "github.com/lablup/backend.ai/internal/domain/entityext"

// Kind is the entity kind of the entity extensions of an ingress gateway (BEP-1096): each
// implementation is one entity extension.
const Kind entityext.Kind = "ingress_gateway"

// KindKubernetes is the entity extension of an ingress gateway that is a Gateway of a Kubernetes cluster.
const KindKubernetes entityext.Name = "kubernetes"

// Spec is the spec type of the entity extensions of an ingress gateway. An implementation runs outside
// this package, so it has no data to declare.
type Spec struct{}

// Registry is the registry of the entity extensions of an ingress gateway.
type Registry = entityext.Registry[Spec]

// kubernetesSettings are the settings of a kubernetes ingress gateway. It has none: its Gateway is in
// columns, which a unique constraint reads.
type kubernetesSettings struct{}

// NewRegistry returns the registry with the built-in entity extension, kubernetes.
func NewRegistry() (*Registry, error) {
	settings, err := entityext.NewShape[kubernetesSettings](nil)
	if err != nil {
		return nil, err
	}
	r := entityext.NewRegistry[Spec](Kind)
	if err := r.Register(entityext.Extension[Spec]{Name: KindKubernetes, Settings: settings}); err != nil {
		return nil, err
	}
	return r, nil
}
