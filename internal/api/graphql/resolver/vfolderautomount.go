package resolver

import "github.com/vikstrous/dataloadgen"

// vFolderAutoMountResolvers is the part of the Resolver the VFolderAutoMount resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type vFolderAutoMountResolvers struct{}

func (*vFolderAutoMountResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
