package metricpresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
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
func (s *Store) GlobalSearch(ctx context.Context, in metricpreset.SearchInput) (query.Result[metricpreset.MetricPreset], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// PublicSearch searches the whole table for an account that may read in the public scope. It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *Store) PublicSearch(ctx context.Context, in metricpreset.SearchInput) (query.Result[metricpreset.MetricPreset], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicSearchRead{s: s, in: in})
}

// publicSearchRead is the read of PublicSearch.
type publicSearchRead struct {
	s  *Store
	in metricpreset.SearchInput
}

func (r publicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: metricpreset.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (publicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[metricpreset.MetricPreset], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[metricpreset.MetricPreset]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}

func (s *Store) searchQuery(in metricpreset.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f metricpreset.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.MetricPresetsID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.MetricPresetsName, *f.Name))
	}
	if f.MetricName != nil {
		cs = append(cs, search.Match(schema.MetricPresetsMetricName, *f.MetricName))
	}
	if f.CategoryID != nil {
		cs = append(cs, categoryCond(*f.CategoryID))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.MetricPresetsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.MetricPresetsUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(metricpreset.Type(), *f.Labels))
	}
	if f.Category != nil {
		cs = append(cs, categoryRelation().Cond(*f.Category))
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

// categoryRelation registers the category of a preset: the to-one relation from the category id
// of the preset to the category row. A preset with no category has no related row.
func categoryRelation() search.Relation[metricpreset.CategoryFilter] {
	return search.NewRelation(categoryFilterCond, search.Link{Child: schema.MetricPresetCategoriesID, Parent: schema.MetricPresetsCategoryID})
}

// categoryFilterCond turns a filter on the category of a preset into a condition.
func categoryFilterCond(f metricpreset.CategoryFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, categoryIDCond(*f.EntityID))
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
	return search.And(cs...)
}

// categoryIDCond turns a UUID filter on the id of a category row into a condition.
func categoryIDCond(f query.UUIDFilter) search.Cond {
	col := schema.MetricPresetCategoriesID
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

func filterConds(fs []metricpreset.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// uuidCond turns a UUID filter on the id column into a condition.
func uuidCond(col schema.Col[entity.MetricPresetID], f query.UUIDFilter) search.Cond {
	id := entity.NewID[entity.MetricPresetKind]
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

func uuidConds(col schema.Col[entity.MetricPresetID], ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(col, entity.NewID[entity.MetricPresetKind](id))
	}
	return out
}

// categoryCond turns a UUID filter on the category into a condition. A not operator matches the
// presets with no category.
func categoryCond(f query.UUIDFilter) search.Cond {
	col := schema.MetricPresetsCategoryID
	id := entity.NewID[entity.MetricPresetCategoryKind]
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, id(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.NotOrNull(col, search.Eq(col, id(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(categoryConds(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.NotOrNull(col, search.Or(categoryConds(f.NotIn)...)))
	}
	return search.And(cs...)
}

func categoryConds(ids []uuid.UUID) []search.Cond {
	out := make([]search.Cond, len(ids))
	for i, id := range ids {
		out[i] = search.Eq(schema.MetricPresetsCategoryID, entity.NewID[entity.MetricPresetCategoryKind](id))
	}
	return out
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.MetricPresetsID, schema.MetricPresetsName, schema.MetricPresetsDescription, schema.MetricPresetsRank,
		schema.MetricPresetsCategoryID, schema.MetricPresetsTargetType, schema.MetricPresetsMetricName,
		schema.MetricPresetsQueryTemplate, schema.MetricPresetsTimeWindow, schema.MetricPresetsFilterLabels,
		schema.MetricPresetsGroupLabels, schema.MetricPresetsCreatedAt, schema.MetricPresetsUpdatedAt,
	}
}

// scanner reads a row of metric_presets.
type scanner struct{}

func (scanner) Scan(r search.Row) (metricpreset.MetricPreset, error) {
	var v metricpreset.MetricPreset
	var target *string
	if err := r.Scan(&v.ID, &v.Name, &v.Description, &v.Rank, &v.CategoryID, &target, &v.MetricName,
		&v.QueryTemplate, &v.TimeWindow, &v.FilterLabels, &v.GroupLabels, &v.CreatedAt, &v.UpdatedAt); err != nil {
		return metricpreset.MetricPreset{}, err
	}
	if target != nil {
		t := metricpreset.TargetType(*target)
		v.TargetType = &t
	}
	if v.FilterLabels == nil {
		v.FilterLabels = []string{}
	}
	if v.GroupLabels == nil {
		v.GroupLabels = []string{}
	}
	return v, nil
}
