package metricpresetcategorystore

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpresetcategory"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *Store) GlobalSearch(ctx context.Context, in metricpresetcategory.SearchInput) (query.Result[metricpresetcategory.MetricPresetCategory], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// PublicSearch searches the whole table for an account that may read in the public scope. It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) PublicSearch(ctx context.Context, in metricpresetcategory.SearchInput) (query.Result[metricpresetcategory.MetricPresetCategory], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicSearchRead{s: s, in: in})
}

// publicSearchRead is the read of PublicSearch.
type publicSearchRead struct {
	s  *Store
	in metricpresetcategory.SearchInput
}

func (r publicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: metricpresetcategory.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (publicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[metricpresetcategory.MetricPresetCategory], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[metricpresetcategory.MetricPresetCategory]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}

func (s *Store) searchQuery(in metricpresetcategory.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f metricpresetcategory.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.MetricPresetCategoriesID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.MetricPresetCategoriesName, *f.Name))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.MetricPresetCategoriesCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.MetricPresetCategoriesUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(metricpresetcategory.Type(), *f.Labels))
	}
	if f.Presets != nil {
		cs = append(cs, presetRelation().Cond(*f.Presets))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

// presetRelation registers the metric presets of a category: the child rows whose category id
// equals the id of the category.
func presetRelation() search.Relation[metricpresetcategory.PresetFilter] {
	return search.NewRelation(presetFilterCond, search.Link{Child: schema.MetricPresetsCategoryID, Parent: schema.MetricPresetCategoriesID})
}

// presetFilterCond turns a filter on a metric preset of a category into a condition.
func presetFilterCond(f metricpresetcategory.PresetFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, presetIDCond(*f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.MetricPresetsName, *f.Name))
	}
	if f.MetricName != nil {
		cs = append(cs, search.Match(schema.MetricPresetsMetricName, *f.MetricName))
	}
	if f.CategoryID != nil {
		cs = append(cs, categoryIDCond(*f.CategoryID))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.MetricPresetsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.MetricPresetsUpdatedAt, *f.UpdatedAt))
	}
	return search.And(cs...)
}

// presetIDCond turns a UUID filter on the id of a metric preset row into a condition.
func presetIDCond(f query.UUIDFilter) search.Cond {
	col := schema.MetricPresetsID
	id := entity.NewID[entity.MetricPresetKind]
	anyOf := func(ids []uuid.UUID) search.Cond {
		out := make([]search.Cond, len(ids))
		for i, v := range ids {
			out[i] = search.Eq(col, id(v))
		}
		return search.Or(out...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

// categoryIDCond turns a UUID filter on the category id of a metric preset row into a
// condition. A not operator matches the presets with no category.
func categoryIDCond(f query.UUIDFilter) search.Cond {
	col := schema.MetricPresetsCategoryID
	id := entity.NewID[entity.MetricPresetCategoryKind]
	anyOf := func(ids []uuid.UUID) search.Cond {
		out := make([]search.Cond, len(ids))
		for i, v := range ids {
			out[i] = search.Eq(col, id(v))
		}
		return search.Or(out...)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

func filterConds(fs []metricpresetcategory.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(col schema.Col[entity.MetricPresetCategoryID], f query.UUIDFilter) search.Cond {
	id := entity.NewID[entity.MetricPresetCategoryKind]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(uuidConds(col, f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(uuidConds(col, f.NotIn)...)))
	}
	return search.And(cs...)
}

func uuidConds(col schema.Col[entity.MetricPresetCategoryID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[entity.MetricPresetCategoryKind](id))
	}
	return out
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.MetricPresetCategoriesID, schema.MetricPresetCategoriesName, schema.MetricPresetCategoriesDescription,
		schema.MetricPresetCategoriesCreatedAt, schema.MetricPresetCategoriesUpdatedAt,
	}
}

// scanner reads a row of metric_preset_categories.
type scanner struct{}

func (scanner) Scan(r search.Row) (metricpresetcategory.MetricPresetCategory, error) {
	var v metricpresetcategory.MetricPresetCategory
	var created, updated time.Time
	if err := r.Scan(&v.ID, &v.Name, &v.Description, &created, &updated); err != nil {
		return metricpresetcategory.MetricPresetCategory{}, err
	}
	v.CreatedAt, v.UpdatedAt = created, updated
	return v, nil
}
