package resolver

import "github.com/vikstrous/dataloadgen"

// sshKeyResolvers is the part of the Resolver the SSHKey resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type sshKeyResolvers struct{}

func (*sshKeyResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
