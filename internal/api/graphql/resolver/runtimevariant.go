package resolver

import "github.com/vikstrous/dataloadgen"

// runtimeVariantResolvers is the part of the Resolver the RuntimeVariant resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type runtimeVariantResolvers struct{}

func (*runtimeVariantResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
