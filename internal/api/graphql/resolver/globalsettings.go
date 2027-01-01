package resolver

import (
	"context"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/globalsettingsapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
)

// globalSettingsResolvers is the part of the Resolver the resolvers of the global values read.
type globalSettingsResolvers struct {
	// GlobalValues runs the operations of the global values.
	GlobalValues globalsettingsapi.Ops
}

func (*globalSettingsResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

// UseGlobalSettings gives the resolver the Ops of the global values.
func (r *Resolver) UseGlobalSettings(ops globalsettingsapi.Ops) { r.GlobalValues = ops }

func (r *Resolver) globalSettings(ctx context.Context) (*gen.GlobalSettings, error) {
	v, err := r.GlobalValues.Read(ctx)
	if err != nil {
		return nil, err
	}
	return &gen.GlobalSettings{MaxAccessTokenLifetimeDays: v.MaxAccessTokenLifetimeDays, UpdatedAt: v.UpdatedAt}, nil
}
