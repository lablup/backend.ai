package resolver

import (
	"context"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/globalsettingsapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/globalsettings"
	"github.com/lablup/backend.ai/internal/domain/patch"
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
	return globalSettingsOf(v), nil
}

func (r *Resolver) updateGlobalSettings(ctx context.Context, input gen.UpdateGlobalSettingsInput) (*gen.GlobalSettings, error) {
	var in globalsettings.UpdateInput
	if n := input.MaxAccessTokenLifetimeDays; n != nil {
		in.MaxAccessTokenLifetimeDays = patch.Set(*n)
	}
	v, err := r.GlobalValues.Update(ctx, in)
	if err != nil {
		return nil, err
	}
	return globalSettingsOf(v), nil
}

func globalSettingsOf(v globalsettings.Settings) *gen.GlobalSettings {
	return &gen.GlobalSettings{MaxAccessTokenLifetimeDays: v.MaxAccessTokenLifetimeDays, UpdatedAt: v.UpdatedAt}
}
