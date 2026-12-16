package runtimevariantstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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
func (s *PresetStore) GlobalSearch(ctx context.Context, in runtimevariant.PresetSearchInput) (query.Result[runtimevariant.Preset], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// PublicSearch searches the whole table for an account that may read in the public scope. It
// reads from the standby when the standby replayed the write positions of the request and
// records no audit entry.
func (s *PresetStore) PublicSearch(ctx context.Context, in runtimevariant.PresetSearchInput) (query.Result[runtimevariant.Preset], error) {
	return pipeline.Read(ctx, s.std.Pipeline, presetPublicSearchRead{s: s, in: in})
}

// presetPublicSearchRead is the read of PublicSearch.
type presetPublicSearchRead struct {
	s  *PresetStore
	in runtimevariant.PresetSearchInput
}

func (r presetPublicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: runtimevariant.PresetPublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (presetPublicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r presetPublicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[runtimevariant.Preset], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[runtimevariant.Preset]{}, err
	}
	return r.s.searcher.Global(ctx, tx, q)
}

func (s *PresetStore) searchQuery(in runtimevariant.PresetSearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: presetFilterCond(in.Filter), Order: order, Page: in.Page, Columns: presetColumns(), Skip: in.Skip}, nil
}

// presetFilterCond turns a filter into a condition: the conditions that are set apply together.
func presetFilterCond(f runtimevariant.PresetFilter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.RuntimeVariantPresetsID, *f.EntityID))
	}
	if f.RuntimeVariantID != nil {
		cs = append(cs, uuidCond(schema.RuntimeVariantPresetsRuntimeVariantID, *f.RuntimeVariantID))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.RuntimeVariantPresetsName, *f.Name))
	}
	if f.Category != nil {
		cs = append(cs, search.MatchNullable(schema.RuntimeVariantPresetsCategory, *f.Category))
	}
	if f.Key != nil {
		cs = append(cs, search.Match(schema.RuntimeVariantPresetsKey, *f.Key))
	}
	if f.Target != nil {
		cs = append(cs, enumCond(schema.RuntimeVariantPresetsPresetTarget, f.Target))
	}
	if f.ValueType != nil {
		cs = append(cs, enumCond(schema.RuntimeVariantPresetsValueType, f.ValueType))
	}
	if f.Required != nil {
		cs = append(cs, search.Eq(schema.RuntimeVariantPresetsRequired, *f.Required))
	}
	if f.RuntimeVersion != nil {
		cs = append(cs, runtimeVersionCond(*f.RuntimeVersion))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.RuntimeVariantPresetsCreatedAt, *f.CreatedAt))
	}
	if f.UpdatedAt != nil {
		cs = append(cs, search.Time(schema.RuntimeVariantPresetsUpdatedAt, *f.UpdatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(runtimevariant.PresetType(), *f.Labels))
	}
	if f.And != nil {
		cs = append(cs, search.And(presetFilterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(presetFilterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(presetFilterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func presetFilterConds(fs []runtimevariant.PresetFilter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = presetFilterCond(f)
	}
	return out
}

// presetChildCond is the condition of a matching mode on the presets of a runtime variant. A
// mode with no condition is invalid, and so is a label filter: a condition inside an Exists
// holds no Exists.
func presetChildCond(f runtimevariant.PresetFilter) search.Cond {
	switch {
	case f.IsEmpty():
		return search.Invalid("some, every and none of a relation filter need at least one condition")
	case hasLabels(f):
		return search.Invalid("a label filter cannot be used inside the filter of the presets of a runtime variant")
	}
	return presetFilterCond(f)
}

func hasLabels(f runtimevariant.PresetFilter) bool {
	if f.Labels != nil {
		return true
	}
	for _, group := range [][]runtimevariant.PresetFilter{f.And, f.Or, f.Not} {
		for _, g := range group {
			if hasLabels(g) {
				return true
			}
		}
	}
	return false
}

// runtimeVersionCond keeps the presets a runtime of the version can use: the added version is
// not after it, and the deprecated version is after it. A preset with no such version, or with
// a version that is not a number, has no limit on that side.
func runtimeVersionCond(text string) search.Cond {
	v, ok := runtimevariant.ParseVersion(text)
	if !ok {
		return search.Invalid("runtimeVersion is not a version such as 1.2.3")
	}
	added := search.Or(
		search.IsNull(schema.RuntimeVariantPresetsAddedVersionMajor),
		versionCond(v, versionColumns{
			major: schema.RuntimeVariantPresetsAddedVersionMajor, minor: schema.RuntimeVariantPresetsAddedVersionMinor,
			patch: schema.RuntimeVariantPresetsAddedVersionPatch,
		}, false),
	)
	deprecated := search.Or(
		search.IsNull(schema.RuntimeVariantPresetsDeprecatedVersionMajor),
		versionCond(v, versionColumns{
			major: schema.RuntimeVariantPresetsDeprecatedVersionMajor, minor: schema.RuntimeVariantPresetsDeprecatedVersionMinor,
			patch: schema.RuntimeVariantPresetsDeprecatedVersionPatch,
		}, true),
	)
	return search.And(added, deprecated)
}

// versionColumns are the columns of the numbers of a version.
type versionColumns struct {
	major, minor, patch schema.Col[int32]
}

// versionCond is the condition that the version in the columns is before v (after v when after
// is set). For after the patch compares strictly: a version equal to v is not after it. For
// before it compares up to and including v.
func versionCond(v runtimevariant.Version, c versionColumns, after bool) search.Cond {
	cmp := func(col schema.Col[int32], n int32, strict, greater bool) search.Cond {
		x := int64(n)
		switch {
		case greater && strict:
			return search.Int(col, query.IntFilter{GreaterThan: &x})
		case greater:
			return search.Int(col, query.IntFilter{GreaterThanOrEqual: &x})
		case strict:
			return search.Int(col, query.IntFilter{LessThan: &x})
		}
		return search.Int(col, query.IntFilter{LessThanOrEqual: &x})
	}
	eq := func(col schema.Col[int32], n int32) search.Cond {
		x := int64(n)
		return search.Int(col, query.IntFilter{Equals: &x})
	}
	return search.Or(
		cmp(c.major, v.Major, true, after),
		search.And(eq(c.major, v.Major), search.Or(
			cmp(c.minor, v.Minor, true, after),
			search.And(eq(c.minor, v.Minor), cmp(c.patch, v.Patch, after, after)),
		)),
	)
}

// enumCond turns an enum filter on the column col into a condition. The column holds no NULL.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T]) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, enumAnyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(enumAnyOf(col, f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

func enumAnyOf[T ~string](col schema.Col[string], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, string(v))
	}
	return search.Or(cs...)
}

// presetColumns are the columns presetScanner reads, in order.
func presetColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.RuntimeVariantPresetsID, schema.RuntimeVariantPresetsRuntimeVariantID, schema.RuntimeVariantPresetsName,
		schema.RuntimeVariantPresetsDescription, schema.RuntimeVariantPresetsRank, schema.RuntimeVariantPresetsPresetTarget,
		schema.RuntimeVariantPresetsValueType, schema.RuntimeVariantPresetsDefaultValue, schema.RuntimeVariantPresetsKey,
		schema.RuntimeVariantPresetsRequired, schema.RuntimeVariantPresetsAddedVersion, schema.RuntimeVariantPresetsDeprecatedVersion,
		schema.RuntimeVariantPresetsCategory, schema.RuntimeVariantPresetsDisplayName, schema.RuntimeVariantPresetsUiOption,
		schema.RuntimeVariantPresetsCreatedAt, schema.RuntimeVariantPresetsUpdatedAt,
	}
}

// presetScanner reads a row of runtime_variant_presets.
type presetScanner struct{}

func (presetScanner) Scan(r search.Row) (runtimevariant.Preset, error) {
	var v runtimevariant.Preset
	var target, valueType string
	if err := r.Scan(&v.ID, &v.RuntimeVariantID, &v.Name, &v.Description, &v.Rank, &target, &valueType, &v.DefaultValue,
		&v.Key, &v.Required, &v.AddedVersion, &v.DeprecatedVersion, &v.Category, &v.DisplayName, &v.UIOption,
		&v.CreatedAt, &v.UpdatedAt); err != nil {
		return runtimevariant.Preset{}, err
	}
	v.Target, v.ValueType = runtimevariant.PresetTarget(target), runtimevariant.PresetValueType(valueType)
	return v, nil
}

// ListByVariant reads one page of the presets under each runtime variant of in.Variants in one
// statement: the filter, the order, the page and the skip apply to each runtime variant on its
// own. The permission is asked of each runtime variant (READ), and one the acting user may not
// read is in Failed with Forbidden. A preset the acting user may not read is left out, as if it
// did not exist, before the page is cut. A runtime variant with no preset has an empty page.
// The default order is the rank. It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry.
func (s *PresetStore) ListByVariant(ctx context.Context, in runtimevariant.VariantListInput) (runtimevariant.VariantLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, variantListRead{s: s, in: in})
}

// variantListRead is the read of ListByVariant.
type variantListRead struct {
	s  *PresetStore
	in runtimevariant.VariantListInput
}

func (variantListRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: runtimevariant.PresetListByVariantOperation()}
}

func (variantListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r variantListRead) Parents() []entity.RuntimeVariantID { return r.in.Variants }

func (r variantListRead) Targets(ctx context.Context, tx pgx.Tx, parents []entity.RuntimeVariantID) ([]entity.RuntimeID, error) {
	ids := make([]uuid.UUID, len(parents))
	for i, p := range parents {
		ids[i] = p.UUID()
	}
	found, err := r.s.q.ListPresetsOfRuntimeVariants(ctx, tx, ids)
	if err != nil {
		return nil, db.TranslateError(err, runtimevariant.PresetType(), errcode.Search)
	}
	out := make([]entity.RuntimeID, len(found))
	for i, id := range found {
		out[i] = id.Runtime()
	}
	return out, nil
}

func (r variantListRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.RuntimeVariantID, readable pipeline.Readable) ([]runtimevariant.VariantList, error) {
	s, in := r.s, r.in
	where := presetFilterCond(in.Filter)
	if !readable.All {
		ids := make([]entity.RuntimeVariantPresetID, 0, len(readable.IDs))
		for _, id := range readable.IDs {
			p, err := entity.As[entity.RuntimeVariantPresetKind](id)
			if err != nil {
				return nil, err
			}
			ids = append(ids, p)
		}
		where = search.And(where, search.In(schema.RuntimeVariantPresetsID, ids))
	}
	order := in.Order
	if order == nil {
		order = []query.Order[runtimevariant.PresetOrderField]{{Field: runtimevariant.PresetOrderRank, Direction: query.Asc}}
	}
	resolved, err := search.Resolve(s.spec, s.orders, order)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[runtimevariant.Preset, entity.RuntimeVariantID]{
		Parents:   parents,
		Column:    schema.RuntimeVariantPresetsRuntimeVariantID,
		Query:     search.Query{Where: where, Order: resolved, Page: in.Page, Columns: presetColumns(), Skip: in.Skip},
		ParentKey: presetVariant{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]runtimevariant.VariantList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[runtimevariant.Preset]{Items: []runtimevariant.Preset{}}
		}
		out[i] = runtimevariant.VariantList{VariantID: p, Page: page}
	}
	return out, nil
}

// presetVariant names the runtime variant of a preset row of a partitioned search.
type presetVariant struct{}

func (presetVariant) ParentOf(p runtimevariant.Preset) entity.RuntimeVariantID {
	return p.RuntimeVariantID
}
