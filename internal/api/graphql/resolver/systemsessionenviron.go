package resolver

import "github.com/vikstrous/dataloadgen"

// systemSessionEnvironResolvers is the part of the Resolver the SystemSessionEnviron resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type systemSessionEnvironResolvers struct{}

func (*systemSessionEnvironResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}
