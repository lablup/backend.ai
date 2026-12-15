package resolver

import (
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
)

// appConfigResolvers is the part of the Resolver the resolvers of the merged app config read: its Ops.
type appConfigResolvers struct {
	// AppConfigs runs the merged read of the app configs. The slot of the entity sets it.
	AppConfigs appconfigapi.MergedOps
}

func (*appConfigResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}

// UseAppConfigs sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseAppConfigs(ops appconfigapi.MergedOps) { r.AppConfigs = ops }
