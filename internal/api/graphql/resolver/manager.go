package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/buildinfo"
)

// managerResolvers is the part of the Resolver the resolvers of the manager version read.
type managerResolvers struct {
	// Build is the version and the commit of the binary. The slot of the manager sets it.
	Build buildinfo.Info
}

func (*managerResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}

// UseManager sets the build info of the resolvers; the slot calls it in connect.
func (r *Resolver) UseManager(info buildinfo.Info) { r.Build = info }

func managerVersion(info buildinfo.Info) *gen.ManagerVersion {
	return &gen.ManagerVersion{Version: info.Version, Commit: info.Commit}
}
