package resourcepresetstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/resourcepreset"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the resource presets of the whole table (a superadmin or a monitor).
// It reads from the standby when the standby replayed the write positions of the request
// (BEP-1094) and records no audit entry. The slots of the page are read by
// resourcePresetRows.Fill.
func (s *Store) GlobalSearch(ctx context.Context, in resourcepreset.SearchInput) (query.Result[resourcepreset.ResourcePreset], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the resource presets of the resource groups named in the input. The
// permission is asked of each group (the bit for the resource preset type in the group), and
// one refused group refuses the whole request. It reads from the standby when the standby
// replayed the write positions of the request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, groups []entity.ResourceGroupID, in resourcepreset.SearchInput) (query.Result[resourcepreset.ResourcePreset], error) {
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, groups: groups, in: in})
}

// scopedSearchRead is the read of ScopedSearch.
type scopedSearchRead struct {
	s      *Store
	groups []entity.ResourceGroupID
	in     resourcepreset.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	scopes := make([]entity.RuntimeID, len(r.groups))
	for i, id := range r.groups {
		scopes[i] = id.Runtime()
	}
	return rbac.ScopeRequirement{Op: resourcepreset.ScopedSearchOperation(), Scopes: scopes}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) (query.Result[resourcepreset.ResourcePreset], error) {
	if err := r.s.groupsExist(ctx, tx, r.groups); err != nil {
		return query.Result[resourcepreset.ResourcePreset]{}, err
	}
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[resourcepreset.ResourcePreset]{}, err
	}
	return r.s.run(ctx, tx, q, g.Scopes)
}

// groupsExist answers not found when a resource group of the list does not exist. It runs
// after the permission check, so a refused request does not tell whether a group exists.
func (s *Store) groupsExist(ctx context.Context, tx pgx.Tx, groups []entity.ResourceGroupID) error {
	ids := make([]uuid.UUID, len(groups))
	for i, id := range groups {
		ids[i] = id.UUID()
	}
	found, err := s.q.ExistingResourceGroups(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, resourcepreset.Type(), errcode.Search)
	}
	have := make(map[entity.ResourceGroupID]bool, len(found))
	for _, id := range found {
		have[id] = true
	}
	for _, id := range groups {
		if !have[id] {
			return errcode.NewEntity(entity.ResourceGroupKind{}.Type(), errcode.Search, errcode.NotFound)
		}
	}
	return nil
}

// PublicSearch searches the resource presets of no resource group. The permission is the bit
// for the resource preset type in the public scope, which every user holds. It reads from the
// standby when the standby replayed the write positions of the request and records no audit
// entry.
func (s *Store) PublicSearch(ctx context.Context, in resourcepreset.SearchInput) (query.Result[resourcepreset.ResourcePreset], error) {
	return pipeline.Read(ctx, s.std.Pipeline, publicSearchRead{s: s, in: in})
}

// publicSearchRead is the read of PublicSearch.
type publicSearchRead struct {
	s  *Store
	in resourcepreset.SearchInput
}

func (r publicSearchRead) Requirement() rbac.Requirement {
	return rbac.ScopeRequirement{Op: resourcepreset.PublicSearchOperation(), Scopes: []entity.RuntimeID{r.s.public}}
}

func (publicSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r publicSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[resourcepreset.ResourcePreset], error) {
	q, err := r.s.searchQuery(r.in)
	if err != nil {
		return query.Result[resourcepreset.ResourcePreset]{}, err
	}
	q.Where = search.And(q.Where, search.IsNull(schema.ResourcePresetsResourceGroupID))
	return r.s.run(ctx, tx, q, nil)
}

// run runs a search of resource presets (in the scopes, or global when there are none) and
// reads the slots of its page.
func (s *Store) run(ctx context.Context, tx pgx.Tx, q search.Query, scopes []entity.RuntimeID) (query.Result[resourcepreset.ResourcePreset], error) {
	var res query.Result[resourcepreset.ResourcePreset]
	var err error
	if scopes == nil {
		res, err = s.searcher.Global(ctx, tx, q)
	} else {
		res, err = s.searcher.Scoped(ctx, tx, scopes, q)
	}
	if err != nil {
		return query.Result[resourcepreset.ResourcePreset]{}, err
	}
	if err := s.fillSlots(ctx, tx, res.Items); err != nil {
		return query.Result[resourcepreset.ResourcePreset]{}, err
	}
	return res, nil
}

// ListUnderGroups reads one page of the resource presets under each resource group of
// in.Groups in one statement: the filter, the order, the page and the skip apply to each group
// on its own. The permission is asked of each group as a scope (the bit for the resource
// preset type), and the list of a group the acting user may not read is empty, not an error.
// It answers one list per group, in request order. It reads from the standby when the standby
// replayed the write positions of the request and records no audit entry.
func (s *Store) ListUnderGroups(ctx context.Context, in resourcepreset.GroupListInput) ([]resourcepreset.GroupList, error) {
	return pipeline.ReadScopeEach(ctx, s.std.Pipeline, groupListRead{s: s, in: in})
}

// groupListRead is the read of ListUnderGroups.
type groupListRead struct {
	s  *Store
	in resourcepreset.GroupListInput
}

func (groupListRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: resourcepreset.GroupListOperation()}
}

func (groupListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r groupListRead) Parents() []entity.ResourceGroupID { return r.in.Groups }

func (groupListRead) Empty(parent entity.ResourceGroupID) resourcepreset.GroupList {
	return resourcepreset.GroupList{GroupID: parent, Page: query.Result[resourcepreset.ResourcePreset]{Items: []resourcepreset.ResourcePreset{}}}
}

func (r groupListRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]resourcepreset.GroupList, error) {
	s := r.s
	parents := make([]entity.ResourceGroupID, len(g.Scopes))
	for i, sc := range g.Scopes {
		id, err := entity.As[entity.ResourceGroupKind](sc)
		if err != nil {
			return nil, errcode.NewEntity(resourcepreset.Type(), errcode.Search, errcode.Internal).Wrap(err)
		}
		parents[i] = id
	}
	q, err := s.searchQuery(r.in.SearchInput)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[resourcepreset.ResourcePreset, entity.ResourceGroupID]{
		Parents:   parents,
		Column:    schema.ResourcePresetsResourceGroupID,
		Query:     q,
		ParentKey: presetGroup{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]resourcepreset.GroupList, len(parents))
	lists := make([][]resourcepreset.ResourcePreset, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[resourcepreset.ResourcePreset]{Items: []resourcepreset.ResourcePreset{}}
		}
		out[i] = resourcepreset.GroupList{GroupID: p, Page: page}
		lists[i] = out[i].Page.Items
	}
	for _, l := range lists {
		if err := s.fillSlots(ctx, tx, l); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// presetGroup names the resource group of a preset row of a partitioned search.
type presetGroup struct{}

func (presetGroup) ParentOf(p resourcepreset.ResourcePreset) entity.ResourceGroupID {
	if p.ResourceGroupID == nil {
		return entity.ResourceGroupID{}
	}
	return *p.ResourceGroupID
}

// searchQuery is the query of a search input: the order and the columns.
func (s *Store) searchQuery(in resourcepreset.SearchInput) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCond(in.Filter), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.ResourcePresetsID, schema.ResourcePresetsName, schema.ResourcePresetsSharedMemory,
		schema.ResourcePresetsResourceGroupID, schema.ResourcePresetsCreatedAt, schema.ResourcePresetsUpdatedAt,
	}
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f resourcepreset.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityID != nil {
		cs = append(cs, idCond(schema.ResourcePresetsID, *f.EntityID, false))
	}
	if f.Name != nil {
		cs = append(cs, search.Match(schema.ResourcePresetsName, *f.Name))
	}
	if f.ResourceGroupID != nil {
		cs = append(cs, idCond(schema.ResourcePresetsResourceGroupID, *f.ResourceGroupID, true))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.ResourcePresetsCreatedAt, *f.CreatedAt))
	}
	if f.Labels != nil {
		cs = append(cs, search.Labels(resourcepreset.Type(), *f.Labels))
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

func filterConds(fs []resourcepreset.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

// idCond turns a UUID filter on the id column col into a condition. A nullable column takes
// a not operator that matches the rows with no value too.
func idCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter, nullable bool) search.Cond {
	not := func(c search.Cond) search.Cond {
		if nullable {
			return search.NotOrNull(col, c)
		}
		return search.Not(c)
	}
	eqs := func(ids []uuid.UUID) []search.Cond {
		out := make([]search.Cond, len(ids))
		for i, id := range ids {
			out[i] = search.Eq(col, entity.NewID[K](id))
		}
		return out
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, entity.NewID[K](*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, entity.NewID[K](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(eqs(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, not(search.Or(eqs(f.NotIn)...)))
	}
	return search.And(cs...)
}

// GlobalAggregate computes the values of the resource presets of the whole table, in total and
// for each group (a superadmin or a monitor, the gate of GlobalSearch). The filter is that of
// GlobalSearch, so the count of the total is the total of a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in resourcepreset.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in resourcepreset.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: resourcepreset.AggregateOperation()}
}

func (aggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r aggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	groups, err := aggregateGroups(r.in.GroupBy, r.in.WithoutNull)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := aggregateOrder(r.in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	return r.s.spec.Aggregate(ctx, tx, search.AggregateQuery{
		Where:  filterCond(r.in.Filter),
		Groups: groups,
		Order:  order,
		Limit:  r.in.Limit,
	})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(resourcepreset.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

func aggregateGroups(in []query.Group[resourcepreset.GroupField], withoutNull bool) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group takes no interval or time zone")
		}
		switch g.Field {
		case resourcepreset.GroupResourceGroup:
			out[i] = search.IDGroup(schema.ResourcePresetsResourceGroupID)
			if withoutNull {
				out[i] = out[i].WithoutNull()
			}
		default:
			return nil, invalidSearch("unknown group field")
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in resourcepreset.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		switch o.Field {
		case resourcepreset.PartResourceGroup:
			ao.By = query.ByKey
			idx := -1
			for j, g := range in.GroupBy {
				if g.Field == resourcepreset.GroupResourceGroup {
					idx = j
				}
			}
			if idx < 0 {
				return nil, invalidSearch("an order by a group key needs the field in groupBy")
			}
			ao.Index = idx
		case resourcepreset.PartCount:
			ao.By = query.ByCount
		default:
			return nil, invalidSearch("unknown order part")
		}
		out[i] = ao
	}
	return out, nil
}
