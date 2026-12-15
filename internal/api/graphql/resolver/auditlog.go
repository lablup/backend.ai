package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/auditlogapi"
)

// auditLogResolvers is the part of the Resolver the AuditLog resolvers read: its Ops fields
// and, in addNodeLoaders, its node loaders.
type auditLogResolvers struct {
	// AuditLogs runs the operations of the AuditLog.
	AuditLogs auditlogapi.Ops
}

func (*auditLogResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}

// UseAuditLogs gives the resolver the Ops of the AuditLogs.
func (r *Resolver) UseAuditLogs(ops auditlogapi.Ops) { r.AuditLogs = ops }
