package resolver

import "github.com/vikstrous/dataloadgen"

// auditLogResolvers is the part of the Resolver the AuditLog resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders. It is empty until the entity moves.
type auditLogResolvers struct{}

func (*auditLogResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}
