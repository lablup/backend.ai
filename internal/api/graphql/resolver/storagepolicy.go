package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/storagepolicyapi"
)

// storagePolicyResolvers is the part of the Resolver the StoragePolicy resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type storagePolicyResolvers struct {
	// StoragePolicies runs the operations of the StoragePolicy.
	StoragePolicies storagepolicyapi.Ops
}

func (*storagePolicyResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[storagePolicyTypeName] = dataloadgen.NewLoader(r.storagePolicyNodes, opts...)
}

// UseStoragePolicies gives the resolver the Ops of the StoragePolicies.
func (r *Resolver) UseStoragePolicies(ops storagepolicyapi.Ops) { r.StoragePolicies = ops }
