package resolver

import "github.com/vikstrous/dataloadgen"

// storageVolumeResolvers is the part of the Resolver the StorageVolume resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type storageVolumeResolvers struct{}

func (*storageVolumeResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
