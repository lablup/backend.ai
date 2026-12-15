package resolver

import "github.com/vikstrous/dataloadgen"

// credentialResolvers is the part of the Resolver the Credential resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type credentialResolvers struct{}

func (*credentialResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
