package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// metricPresetListLoader is the listLoader of the `presets` field of a category.
type metricPresetListLoader = listLoader[uuid.UUID, metricpreset.CategoryListInput, *gen.MetricPresetPage]

// newMetricPresetListLoader returns the loader of the `presets` field of a category. Each
// group of keys is read with one list of the presets of all its categories.
func newMetricPresetListLoader(r *Resolver, opts ...dataloadgen.Option) *metricPresetListLoader {
	return newListLoader(r.metricPresetLists, opts...)
}

// metricPresetLists reads the page of the presets of each category of parents. A category the
// list does not return is NotFound.
func (r *Resolver) metricPresetLists(ctx context.Context, parents []uuid.UUID, in metricpreset.CategoryListInput) (listPages[uuid.UUID, *gen.MetricPresetPage], error) {
	in.Categories = nil
	for _, p := range parents {
		in.Categories = append(in.Categories, metricPresetCategoryID(p))
	}
	res, err := r.MetricPresets.ListByCategory(ctx, in)
	if err != nil {
		return listPages[uuid.UUID, *gen.MetricPresetPage]{}, err
	}
	pages := make(map[uuid.UUID]*gen.MetricPresetPage, len(res.Successes))
	for _, list := range res.Successes {
		pages[list.CategoryID.UUID()] = metricPresetPage(list.Page)
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	for _, p := range parents {
		if _, ok := pages[p]; !ok && failed[p] == nil {
			failed[p] = errcode.NewEntity(metricpreset.Type(), errcode.Search, errcode.NotFound)
		}
	}
	return listPages[uuid.UUID, *gen.MetricPresetPage]{Pages: pages, Failed: failed}, nil
}

// metricPresetPageOf returns the page of the presets under the category, through the loader of
// the request.
func metricPresetPageOf(ctx context.Context, l *metricPresetListLoader, category uuid.UUID, filter *gen.MetricPresetFilter, orderBy []*gen.MetricPresetOrderBy, limit, offset *int, skip query.Skip) (*gen.MetricPresetPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	name, err := argsName(struct {
		Filter  *gen.MetricPresetFilter
		OrderBy []*gen.MetricPresetOrderBy
		Limit   *int
		Offset  *int
		Skip    query.Skip
	}{filter, orderBy, limit, offset, skip})
	if err != nil {
		return nil, err
	}
	in := metricpreset.CategoryListInput{Page: page, Skip: skip}
	if filter != nil {
		if in.Filter, err = metricPresetBaseFilter(*filter); err != nil {
			return nil, err
		}
	}
	if orderBy != nil {
		in.Order = metricPresetOrders(orderBy)
	}
	return l.load(ctx, category, name, in)
}
