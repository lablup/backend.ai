package resolver

import (
	"encoding/json"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/appconfigapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/appconfig"
)

// appConfigResolvers is the part of the Resolver the resolvers of the merged app config read: its Ops.
type appConfigResolvers struct {
	// AppConfigs runs the merged read of the app configs. The slot of the entity sets it.
	AppConfigs appconfigapi.MergedOps
}

func (*appConfigResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {}

// UseAppConfigs sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseAppConfigs(ops appconfigapi.MergedOps) { r.AppConfigs = ops }

func appConfigList(res []appconfig.Merged) *gen.AppConfigList {
	out := &gen.AppConfigList{Items: make([]*gen.AppConfig, len(res))}
	for i, m := range res {
		out.Items[i] = &gen.AppConfig{Name: m.Name, Settings: json.RawMessage(m.Settings)}
	}
	return out
}
