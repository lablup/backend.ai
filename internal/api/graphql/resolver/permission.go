package resolver

import "github.com/vikstrous/dataloadgen"

// permissionResolvers is the part of the Resolver the Permission resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type permissionResolvers struct{}

func (*permissionResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
