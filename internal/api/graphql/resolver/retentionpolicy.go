package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/retentionpolicyapi"
)

// retentionPolicyResolvers is the part of the Resolver the RetentionPolicy resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type retentionPolicyResolvers struct {
	// RetentionPolicies runs the operations of the RetentionPolicy.
	RetentionPolicies retentionpolicyapi.Ops
}

func (*retentionPolicyResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[retentionPolicyTypeName] = dataloadgen.NewLoader(r.retentionPolicyNodes, opts...)
}

// UseRetentionPolicies gives the resolver the Ops of the RetentionPolicies.
func (r *Resolver) UseRetentionPolicies(ops retentionpolicyapi.Ops) { r.RetentionPolicies = ops }
