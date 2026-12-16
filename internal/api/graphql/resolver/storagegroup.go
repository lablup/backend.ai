package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/storagegroupapi"
)

// storageGroupResolvers is the part of the Resolver the StorageGroup resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type storageGroupResolvers struct {
	// StorageGroups runs the operations of the StorageGroup.
	StorageGroups storagegroupapi.Ops
}

func (*storageGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[storageGroupTypeName] = dataloadgen.NewLoader(r.storageGroupNodes, opts...)
}

// UseStorageGroups gives the resolver the Ops of the StorageGroups.
func (r *Resolver) UseStorageGroups(ops storagegroupapi.Ops) { r.StorageGroups = ops }
