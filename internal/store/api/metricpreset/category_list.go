package metricpresetstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListByCategory reads one page of the presets under each category of in.Categories in one
// statement, for every signed-in user: the filter, the order, the page and the skip apply to each
// category on its own. A category with no preset, or that does not exist, has an empty page. The
// default order is the rank. It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry.
func (s *Store) ListByCategory(ctx context.Context, in metricpreset.CategoryListInput) ([]metricpreset.CategoryList, error) {
	return pipeline.ReadSignedIn(ctx, s.std.Pipeline, categoryListRead{s: s, in: in})
}

// categoryListRead is the read of ListByCategory.
type categoryListRead struct {
	s  *Store
	in metricpreset.CategoryListInput
}

func (categoryListRead) Operation() rbac.Operation { return metricpreset.ListByCategoryOperation() }

func (categoryListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r categoryListRead) Read(ctx context.Context, tx pgx.Tx) ([]metricpreset.CategoryList, error) {
	s, in := r.s, r.in
	parents := in.Categories
	order := in.Order
	if order == nil {
		order = []query.Order[metricpreset.OrderField]{{Field: metricpreset.OrderRank, Direction: query.Asc}}
	}
	resolved, err := search.Resolve(s.spec, s.orders, order)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[metricpreset.MetricPreset, entity.MetricPresetCategoryID]{
		Parents:   parents,
		Column:    schema.MetricPresetsCategoryID,
		Query:     search.Query{Where: filterCond(in.Filter), Order: resolved, Page: in.Page, Columns: searchColumns(), Skip: in.Skip},
		ParentKey: presetCategory{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]metricpreset.CategoryList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[metricpreset.MetricPreset]{Items: []metricpreset.MetricPreset{}}
		}
		out[i] = metricpreset.CategoryList{CategoryID: p, Page: page}
	}
	return out, nil
}

// presetCategory names the category of a preset row of a partitioned search.
type presetCategory struct{}

func (presetCategory) ParentOf(p metricpreset.MetricPreset) entity.MetricPresetCategoryID {
	if p.CategoryID == nil {
		return entity.MetricPresetCategoryID{}
	}
	return *p.CategoryID
}
