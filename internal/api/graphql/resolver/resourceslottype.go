package resolver

import "github.com/vikstrous/dataloadgen"

// resourceSlotTypeResolvers is the part of the Resolver the ResourceSlotType resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type resourceSlotTypeResolvers struct{}

func (*resourceSlotTypeResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
