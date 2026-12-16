package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/storageprofileapi"
)

// storageProfileResolvers is the part of the Resolver the StorageProfile resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type storageProfileResolvers struct {
	// StorageProfiles runs the operations of the StorageProfile.
	StorageProfiles storageprofileapi.Ops
}

func (*storageProfileResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[storageProfileTypeName] = dataloadgen.NewLoader(r.storageProfileNodes, opts...)
}

// UseStorageProfiles gives the resolver the Ops of the StorageProfiles.
func (r *Resolver) UseStorageProfiles(ops storageprofileapi.Ops) { r.StorageProfiles = ops }
