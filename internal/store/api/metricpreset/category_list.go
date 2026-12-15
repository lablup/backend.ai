package metricpresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// ListByCategory reads one page of the presets under each category of in.Categories in one
// statement: the filter, the order, the page and the skip apply to each category on its own.
// The permission is asked of each category (READ), and a category the acting user may not read
// is in Failed with Forbidden. A preset the acting user may not read is left out, as if it did
// not exist, before the page is cut. A category with no preset has an empty page. The default
// order is the rank. It reads from the standby when the standby replayed the write positions of
// the request and records no audit entry.
func (s *Store) ListByCategory(ctx context.Context, in metricpreset.CategoryListInput) (metricpreset.CategoryLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, categoryListRead{s: s, in: in})
}

// categoryListRead is the read of ListByCategory.
type categoryListRead struct {
	s  *Store
	in metricpreset.CategoryListInput
}

func (categoryListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: metricpreset.ListByCategoryOperation()}
}

func (categoryListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r categoryListRead) Parents() []entity.MetricPresetCategoryID { return r.in.Categories }

func (r categoryListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.MetricPresetCategoryID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	found, err := r.s.q.ListPresetsOfCategories(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, metricpreset.Type(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r categoryListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.MetricPresetCategoryID, readable pipeline.Readable) ([]metricpreset.CategoryList, error) {
	s, in := r.s, r.in
	where := filterCond(in.Filter)
	if !readable.All {
		ids := make([]entity.MetricPresetID, 0, len(readable.IDs))
		for _, id := range readable.IDs {
			p, err := entity.As[entity.MetricPresetKind](id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, p)
		}
		where = search.And(where, search.In(schema.MetricPresetsID, ids))
	}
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
		Query:     search.Query{Where: where, Order: resolved, Page: in.Page, Columns: searchColumns(), Skip: in.Skip},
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
