package runtimevariantstore

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the whole table. The gate is the global READ. It reads from the
// standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry.
func (s *VariantStore) GlobalSearch(ctx context.Context, in runtimevariant.VariantSearchInput) (query.Result[runtimevariant.Variant], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// PublicSearch searches the whole table for an account that may read in the public scope. It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *VariantStore) PublicSearch(ctx context.Context, in runtimevariant.VariantSearchInput) (query.Result[runtimevariant.Variant], error) {
	return pipeline.Read(ctx, s.std.Pipeline, variantPublicSearchRead{s: s, in: in})
}

// variantPublicSearchRead is the read of PublicSearch.
type variantPublicSearchRead struct {
	s  *VariantStore
	in runtimevariant.VariantSearchInput
}

func (r variantPublicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: runtimevariant.VariantPublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (variantPublicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r variantPublicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[runtimevariant.Variant], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[runtimevariant.Variant]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}

func (s *VariantStore) searchQuery(in runtimevariant.VariantSearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: variantFilterCond(in.Filter), Order: order, Page: in.Page, Columns: variantColumns(), Skip: in.Skip}, nil
}

// variantFilterCond turns a filter into a condition: the conditions that are set apply together.
func variantFilterCond(f runtimevariant.VariantFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.RuntimeVariantsID, *f.EntityID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.RuntimeVariantsName, *f.Name))
	}
	if f.Description != nil {
		cs = append(cs, search.MatchNullable(schema.RuntimeVariantsDescription, *f.Description))
	}
	if f.ReadsVfolderConfigFiles != nil {
		cs = append(cs, search.Eq(schema.RuntimeVariantsReadsVfolderConfigFiles, *f.ReadsVfolderConfigFiles))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.RuntimeVariantsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.RuntimeVariantsUpdatedAt, *f.UpdatedAt))
	}
	if f.Presets != nil {
		cs = append(cs, presetRelationCond(*f.Presets))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(runtimevariant.VariantType(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(variantFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(variantFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(variantFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func variantFilterConds(fs []runtimevariant.VariantFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = variantFilterCond(f)
	}
	return out
}

// presetRelationCond turns the condition of a runtime variant search on its presets into a
// condition on the runtime variant: some is an Exists, none its negation, every the negation
// of an Exists of the presets that do not match, so a runtime variant with no preset satisfies
// it, and exists tells whether there is a preset at all. A matching mode with no condition, and
// a filter that sets no mode, are invalid.
func presetRelationCond(r runtimevariant.PresetRelationFilter) search.Cond {
	join := schema.RuntimeVariantPresetsRuntimeVariantID
	var cs []search.Cond
	if r.Some != nil {
		cs = append(cs, search.Exists(join, presetChildCond(*r.Some)))
	}
	if r.None != nil {
		cs = append(cs, search.Not(search.Exists(join, presetChildCond(*r.None))))
	}
	if r.Every != nil {
		cs = append(cs, search.Not(search.Exists(join, search.Not(presetChildCond(*r.Every)))))
	}
	if r.Exists != nil {
		has := search.Exists(join, search.And())
		if !*r.Exists {
			has = search.Not(has)
		}
		cs = append(cs, has)
	}
	if len(cs) == 0 {
		return search.Invalid("a relation filter needs one of some, every, none and exists")
	}
	return search.And(cs...)
}

// variantColumns are the columns variantScanner reads, in order.
func variantColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RuntimeVariantsID, schema.RuntimeVariantsName, schema.RuntimeVariantsDescription,
		schema.RuntimeVariantsReadsVfolderConfigFiles, schema.RuntimeVariantsDefaultModelDefinition,
		schema.RuntimeVariantsCreatedAt, schema.RuntimeVariantsUpdatedAt,
		schema.RuntimeVariantsMetricsPort, schema.RuntimeVariantsMetricsPath,
	}
}

// variantScanner reads a row of runtime_variants.
type variantScanner struct{}

func (variantScanner) Scan(r search.Row) (runtimevariant.Variant, error) {
	var v runtimevariant.Variant
	var port *int32
	var path *string
	if err := r.Scan(&v.ID, &v.Name, &v.Description, &v.ReadsVfolderConfigFiles, &v.DefaultModelDefinition,
		&v.CreatedAt, &v.UpdatedAt, &port, &path); err != nil {
		return runtimevariant.Variant{}, err
	}
	v.MetricsEndpoint = metricsEndpointOf(port, path)
	return v, nil
}
