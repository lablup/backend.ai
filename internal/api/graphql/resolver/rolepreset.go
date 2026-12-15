package resolver

import "github.com/vikstrous/dataloadgen"

// rolePresetResolvers is the part of the Resolver the RolePreset resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type rolePresetResolvers struct{}

func (*rolePresetResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
