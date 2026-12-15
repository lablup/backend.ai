package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/clientipmaskingapi"
)

// clientIPMaskingPolicyResolvers is the part of the Resolver the ClientIPMaskingPolicy resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type clientIPMaskingPolicyResolvers struct {
	// ClientIPMaskingPolicies runs the operations of the ClientIPMaskingPolicy.
	ClientIPMaskingPolicies clientipmaskingapi.Ops
}

func (*clientIPMaskingPolicyResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[clientIPMaskingPolicyTypeName] = dataloadgen.NewLoader(r.clientIPMaskingPolicyNodes, opts...)
}

// UseClientIPMaskingPolicies gives the resolver the Ops of the ClientIPMaskingPolicies.
func (r *Resolver) UseClientIPMaskingPolicies(ops clientipmaskingapi.Ops) {
	r.ClientIPMaskingPolicies = ops
}
