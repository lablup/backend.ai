package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

// runtimeVariantPresetPageOf reads the page of the presets under the runtime variant. A runtime
// variant that does not exist or that the acting user may not read is the error of the field.
func (r *Resolver) runtimeVariantPresetPageOf(ctx context.Context, variant uuid.UUID, filter *gen.RuntimeVariantPresetFilter, orderBy []*gen.RuntimeVariantPresetOrderBy, limit, offset *int, skip query.Skip) (*gen.RuntimeVariantPresetPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	parent := runtimeVariantID(variant)
	in := runtimevariant.VariantListInput{Variants: []entity.RuntimeVariantID{parent}, Page: page, Skip: skip}
	if filter != nil {
		in.Filter = runtimeVariantPresetBaseFilter(*filter)
	}
	if orderBy != nil {
		in.Order = runtimeVariantPresetOrders(orderBy)
	}
	res, err := r.RuntimeVariantPresets.ListByVariant(ctx, in)
	if err != nil {
		return nil, err
	}
	for _, f := range res.Failed {
		return nil, f.Err
	}
	for _, l := range res.Successes {
		if l.VariantID == parent {
			return runtimeVariantPresetPage(l.Page), nil
		}
	}
	return nil, errcode.NewEntity(runtimevariant.PresetType(), errcode.Search, errcode.NotFound)
}

// runtimeVariantDeploymentPresetPageOf reads the page of the deployment revision presets of the
// runtime variant, as a public search with the variant as one more condition.
func (r *Resolver) runtimeVariantDeploymentPresetPageOf(ctx context.Context, variant uuid.UUID, filter *gen.DeploymentRevisionPresetFilter, orderBy []*gen.DeploymentRevisionPresetOrderBy, limit, offset *int) (*gen.DeploymentRevisionPresetPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := deploymentrevisionpreset.SearchInput{Page: page, Skip: pageSkip(ctx)}
	parent := deploymentrevisionpreset.Filter{RuntimeVariantID: &query.UUIDFilter{Equals: &variant}}
	in.Filter = parent
	if filter != nil {
		in.Filter = deploymentrevisionpreset.Filter{And: []deploymentrevisionpreset.Filter{deploymentRevisionPresetBaseFilter(*filter), parent}}
	}
	in.Order = []query.Order[deploymentrevisionpreset.OrderField]{{Field: deploymentrevisionpreset.OrderRank, Direction: query.Asc}}
	if orderBy != nil {
		in.Order = deploymentRevisionPresetOrders(orderBy)
	}
	res, err := r.DeploymentRevisionPresets.PublicSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return deploymentRevisionPresetPage(res), nil
}
