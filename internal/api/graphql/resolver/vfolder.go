package resolver

import "github.com/vikstrous/dataloadgen"

// vFolderResolvers is the part of the Resolver the VFolder resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type vFolderResolvers struct{}

func (*vFolderResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
