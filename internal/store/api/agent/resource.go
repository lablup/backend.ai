package agentstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/agent/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// resourceScanner reads the id of a row of agent resources. fillResources reads the rest.
type resourceScanner struct{}

func (resourceScanner) Scan(r search.Row) (agent.Resource, error) {
	var id uuid.UUID
	if err := r.Scan(&id); err != nil {
		return agent.Resource{}, err
	}
	return agent.Resource{ID: entity.NewFieldID[agent.ResourceKind](id)}, nil
}

// ResourceGlobalSearch searches the agent resources of the whole table (a superadmin or a
// monitor). It reads from the standby when the standby replayed the write positions of the
// request and records no audit entry.
func (s *Store) ResourceGlobalSearch(ctx context.Context, in agent.ResourceSearchInput) (query.Result[agent.Resource], error) {
	return pipeline.Read(ctx, s.std.Pipeline, resourceSearchRead{s: s, in: in})
}

type resourceSearchRead struct {
	s  *Store
	in agent.ResourceSearchInput
}

func (resourceSearchRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: agent.ResourceSearchOperation()}
}

func (resourceSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r resourceSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[agent.Resource], error) {
	return r.s.resourcePage(ctx, tx, r.in, search.Cond{})
}

// ResourceScopedSearch searches the agent resources of the agents of the scope. The gate is the
// READ of every agent, and one that is refused refuses all of them; the global READ of the
// agents passes as well. It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry.
func (s *Store) ResourceScopedSearch(ctx context.Context, in agent.ResourceScopedSearchInput) (query.Result[agent.Resource], error) {
	if len(in.Agents) == 0 || len(in.Agents) > agent.MaxResourceScopes {
		return query.Result[agent.Resource]{}, agent.Invalid(errcode.Search, "a scoped search names 1 to 100 agents")
	}
	return pipeline.Read(ctx, s.std.Pipeline, resourceScopedRead{s: s, in: in})
}

type resourceScopedRead struct {
	s  *Store
	in agent.ResourceScopedSearchInput
}

func (r resourceScopedRead) Requirement() rbac.Requirement {
	return ownersRequirement(r.in.Agents)
}

func ownersRequirement(ids []entity.AgentID) rbac.Requirement {
	owners := make([]rbac.SingleRequirement, len(ids))
	for i, id := range ids {
		owners[i] = rbac.SingleRequirement{Op: agent.ResourceScopedSearchOperation(), ID: id.Runtime()}
	}
	return rbac.FieldRequirement{Owners: owners, Global: agent.ResourceSearchOperation()}
}

func (resourceScopedRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r resourceScopedRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[agent.Resource], error) {
	return r.s.resourcePage(ctx, tx, r.in.ResourceSearchInput, search.In(schema.AgentResourcesAgentID, r.in.Agents))
}

// resourcePage reads one page of the agent resources under the condition of the filter and
// the extra condition, then reads the rest of each row.
func (s *Store) resourcePage(ctx context.Context, tx pgx.Tx, in agent.ResourceSearchInput, extra search.Cond) (query.Result[agent.Resource], error) {
	order, err := search.Resolve(s.resSpec, s.resOrders, in.Order)
	if err != nil {
		return query.Result[agent.Resource]{}, err
	}
	where, err := s.resourceCond(ctx, tx, in.Filter)
	if err != nil {
		return query.Result[agent.Resource]{}, err
	}
	res, err := s.resSearcher.Global(ctx, tx, search.Query{
		Where: search.And(where, extra), Order: order, Page: in.Page, Skip: in.Skip,
		Columns: []schema.AnyCol{schema.AgentResourcesID},
	})
	if err != nil {
		return query.Result[agent.Resource]{}, err
	}
	if err := s.fillResources(ctx, tx, res.Items); err != nil {
		return query.Result[agent.Resource]{}, err
	}
	return res, nil
}

// fillResources replaces each item with the full row, in the order of items.
func (s *Store) fillResources(ctx context.Context, tx pgx.Tx, items []agent.Resource) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	for i, it := range items {
		ids[i] = it.ID.UUID()
	}
	rows, err := s.q.ListResourcesByID(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, agent.ResourceType(), errcode.Search)
	}
	byID := make(map[uuid.UUID]agent.Resource, len(rows))
	for _, r := range rows {
		byID[r.ID] = toResource(sqlgen.ListAgentResourcesRow(r))
	}
	for i := range items {
		items[i] = byID[items[i].ID.UUID()]
	}
	return nil
}

// resourceCond turns a filter into a condition. The slot name and the fields of the agent are
// read first into the ids they match (equals and in only), so a filter that names them reads
// the tables of the slot type and the agent before the search.
func (s *Store) resourceCond(ctx context.Context, tx pgx.Tx, f agent.ResourceFilter) (search.Cond, error) {
	var cs []search.Cond
	if f.FieldID != nil {
		cs = append(cs, rawIDCond(schema.AgentResourcesID, *f.FieldID))
	}
	if f.AgentID != nil {
		cs = append(cs, idCond(schema.AgentResourcesAgentID, *f.AgentID))
	}
	for _, d := range []struct {
		col schema.Col[pgtype.Numeric]
		f   *query.DecimalFilter
	}{{schema.AgentResourcesCapacity, f.Capacity}, {schema.AgentResourcesPrereserved, f.Prereserved},
		{schema.AgentResourcesReserved, f.Reserved}, {schema.AgentResourcesUsed, f.Used}} {
		if d.f != nil {
			cs = append(cs, search.Numeric(d.col, *d.f))
		}
	}
	slot, err := s.slotCond(ctx, tx, f.SlotName)
	if err != nil {
		return search.Cond{}, err
	}
	parent, err := s.parentCond(ctx, tx, f)
	if err != nil {
		return search.Cond{}, err
	}
	cs = append(cs, slot, parent)
	subs := []struct {
		list []agent.ResourceFilter
		mode func(...search.Cond) search.Cond
	}{{f.And, search.And}, {f.Or, search.Or}}
	for _, sub := range subs {
		if sub.list == nil {
			continue
		}
		c, err := s.resourceConds(ctx, tx, sub.list)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, sub.mode(c...))
	}
	if f.Not != nil {
		c, err := s.resourceConds(ctx, tx, f.Not)
		if err != nil {
			return search.Cond{}, err
		}
		cs = append(cs, search.Not(search.Or(c...)))
	}
	return search.And(cs...), nil
}

func (s *Store) resourceConds(ctx context.Context, tx pgx.Tx, fs []agent.ResourceFilter) ([]search.Cond, error) {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		c, err := s.resourceCond(ctx, tx, f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// rawIDCond turns a UUID filter on a plain uuid column into a condition.
func rawIDCond(col schema.Col[uuid.UUID], f query.UUIDFilter) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(search.Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		out := make([]search.Cond, len(f.In))
		for i, id := range f.In {
			out[i] = search.Eq(col, id)
		}
		cs = append(cs, search.Or(out...))
	}
	if f.NotIn != nil {
		out := make([]search.Cond, len(f.NotIn))
		for i, id := range f.NotIn {
			out[i] = search.Eq(col, id)
		}
		cs = append(cs, search.Not(search.Or(out...)))
	}
	return search.And(cs...)
}

func invalidResource(msg string) error {
	return errcode.NewEntity(agent.ResourceType(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// slotCond matches the rows of the slots a name filter (equals or in) names.
func (s *Store) slotCond(ctx context.Context, tx pgx.Tx, f *query.StringFilter) (search.Cond, error) {
	if f == nil {
		return search.Cond{}, nil
	}
	names, ok := equalsOrIn(f)
	if !ok {
		return search.Cond{}, invalidResource("the slot name filter takes equals or in")
	}
	ids, err := s.q.SlotTypeIDsByName(ctx, tx, names)
	if err != nil {
		return search.Cond{}, db.TranslateError(err, agent.ResourceType(), errcode.Search)
	}
	return search.In(schema.AgentResourcesResourceSlotTypeID, ids), nil
}

func equalsOrIn(f *query.StringFilter) ([]string, bool) {
	switch {
	case f.Equals != nil && f.In == nil && f.NotEquals == nil && f.NotIn == nil:
		return []string{*f.Equals}, true
	case f.In != nil && f.Equals == nil && f.NotEquals == nil && f.NotIn == nil:
		return f.In, true
	}
	return nil, false
}

// parentCond matches the rows of the agents the resource group, status and schedulable fields
// of the filter select.
func (s *Store) parentCond(ctx context.Context, tx pgx.Tx, f agent.ResourceFilter) (search.Cond, error) {
	if f.ResourceGroupID == nil && f.Status == nil && f.Schedulable == nil {
		return search.Cond{}, nil
	}
	var groups []uuid.UUID
	statuses := []string{}
	if f.ResourceGroupID != nil {
		ids, ok := uuidEqualsOrIn(*f.ResourceGroupID)
		if !ok {
			return search.Cond{}, invalidResource("the resource group filter takes equals or in")
		}
		groups = ids
		if len(ids) == 0 {
			return search.In(schema.AgentResourcesAgentID, []entity.AgentID{}), nil
		}
	}
	if f.Status != nil {
		st, ok := statusEqualsOrIn(*f.Status)
		if !ok {
			return search.Cond{}, invalidResource("the status filter takes equals or in")
		}
		statuses = st
		if len(st) == 0 {
			return search.In(schema.AgentResourcesAgentID, []entity.AgentID{}), nil
		}
	}
	var schedulable pgtype.Bool
	if f.Schedulable != nil {
		schedulable = pgtype.Bool{Bool: *f.Schedulable, Valid: true}
	}
	var ids []entity.AgentID
	var err error
	if f.ResourceGroupID != nil {
		ids, err = s.q.AgentIDsInGroups(ctx, tx, sqlgen.AgentIDsInGroupsParams{GroupIds: groups, Statuses: statuses, Schedulable: schedulable})
	} else {
		if len(statuses) == 0 {
			statuses = allStatuses()
		}
		ids, err = s.q.AgentIDsByStatus(ctx, tx, sqlgen.AgentIDsByStatusParams{Statuses: statuses, Schedulable: schedulable})
	}
	if err != nil {
		return search.Cond{}, db.TranslateError(err, agent.Type(), errcode.Search)
	}
	return search.In(schema.AgentResourcesAgentID, ids), nil
}

// allStatuses lists the valid agent statuses. A schedulable-only filter selects through them
// because every agent has a runtime object.
func allStatuses() []string {
	all := agent.Statuses()
	out := make([]string, len(all))
	for i, st := range all {
		out[i] = string(st)
	}
	return out
}

func uuidEqualsOrIn(f query.UUIDFilter) ([]uuid.UUID, bool) {
	switch {
	case f.Equals != nil && f.In == nil && f.NotEquals == nil && f.NotIn == nil:
		return []uuid.UUID{*f.Equals}, true
	case f.In != nil && f.Equals == nil && f.NotEquals == nil && f.NotIn == nil:
		return f.In, true
	}
	return nil, false
}

func statusEqualsOrIn(f query.EnumFilter[agent.Status]) ([]string, bool) {
	var vs []agent.Status
	switch {
	case f.Equals != nil && f.In == nil && f.NotEquals == nil && f.NotIn == nil:
		vs = []agent.Status{*f.Equals}
	case f.In != nil && f.Equals == nil && f.NotEquals == nil && f.NotIn == nil:
		vs = f.In
	default:
		return nil, false
	}
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = string(v)
	}
	return out, true
}

// ResourceGlobalAggregate sums the agent resources of the whole table, in total and for each
// group (the gate of ResourceGlobalSearch).
func (s *Store) ResourceGlobalAggregate(ctx context.Context, in agent.ResourceAggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, resourceAggregateRead{s: s, in: in})
}

type resourceAggregateRead struct {
	s     *Store
	in    agent.ResourceAggregateInput
	extra func(context.Context, pgx.Tx) (search.Cond, error)
	req   rbac.Requirement
}

func (r resourceAggregateRead) Requirement() rbac.Requirement {
	if r.req != nil {
		return r.req
	}
	return rbac.GlobalRequirement{Op: agent.ResourceSearchOperation()}
}

func (resourceAggregateRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r resourceAggregateRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.AggregateResult, error) {
	var extra search.Cond
	if r.extra != nil {
		c, err := r.extra(ctx, tx)
		if err != nil {
			return query.AggregateResult{}, err
		}
		extra = c
	}
	return r.s.resourceAggregate(ctx, tx, r.in, extra)
}

// ResourceScopedAggregates answers the aggregate for each scope, in request order. A scope the
// acting user may not read, or that does not exist, has the reason in Err and the others are
// still answered.
func (s *Store) ResourceScopedAggregates(ctx context.Context, in agent.ScopedResourceAggregateInput) ([]agent.ScopedResourceAggregate, error) {
	if len(in.Scopes) == 0 || len(in.Scopes) > agent.MaxResourceScopes {
		return nil, agent.Invalid(errcode.Search, "a scoped aggregate names 1 to 100 scopes")
	}
	out := make([]agent.ScopedResourceAggregate, len(in.Scopes))
	for i, sc := range in.Scopes {
		if err := sc.Validate(); err != nil {
			return nil, err
		}
		out[i].Scope = sc
		r := s.scopedAggregateRead(sc, in.ResourceAggregateInput)
		res, err := pipeline.Read(ctx, s.std.Pipeline, r)
		if err != nil {
			out[i].Err = err
			continue
		}
		out[i].Result = res
	}
	return out, nil
}

func (s *Store) scopedAggregateRead(sc agent.ResourceScope, in agent.ResourceAggregateInput) resourceAggregateRead {
	r := resourceAggregateRead{s: s, in: in}
	if sc.Agent != nil {
		id := *sc.Agent
		r.req = ownersRequirement([]entity.AgentID{id})
		r.extra = func(context.Context, pgx.Tx) (search.Cond, error) {
			return search.Eq(schema.AgentResourcesAgentID, id), nil
		}
		return r
	}
	group := *sc.ResourceGroup
	r.req = rbac.ScopeRequirement{Op: agent.ResourceScopedGroupOperation(), Scopes: []entity.RuntimeID{group.Runtime()}}
	r.extra = func(ctx context.Context, tx pgx.Tx) (search.Cond, error) {
		ids, err := s.q.AgentIDsInGroups(ctx, tx, sqlgen.AgentIDsInGroupsParams{GroupIds: []uuid.UUID{group.UUID()}, Statuses: []string{}})
		if err != nil {
			return search.Cond{}, db.TranslateError(err, agent.Type(), errcode.Search)
		}
		return search.In(schema.AgentResourcesAgentID, ids), nil
	}
	return r
}

// resourceAggregate runs the aggregate under the filter and the extra condition. The groups by
// slot name are by slot type id, and the keys are turned into names afterwards.
func (s *Store) resourceAggregate(ctx context.Context, tx pgx.Tx, in agent.ResourceAggregateInput, extra search.Cond) (query.AggregateResult, error) {
	where, err := s.resourceCond(ctx, tx, in.Filter)
	if err != nil {
		return query.AggregateResult{}, err
	}
	groups, err := resourceGroups(in.GroupBy, in.WithoutNull)
	if err != nil {
		return query.AggregateResult{}, err
	}
	order, err := resourceAggregateOrder(in)
	if err != nil {
		return query.AggregateResult{}, err
	}
	res, err := s.resSpec.Aggregate(ctx, tx, search.AggregateQuery{
		Where: search.And(where, extra), Groups: groups, Order: order, Limit: in.Limit, Measures: resourceMeasures(),
	})
	if err != nil {
		return query.AggregateResult{}, err
	}
	return res, s.slotKeysToNames(ctx, tx, in.GroupBy, &res)
}

func resourceMeasures() []search.Measure {
	return []search.Measure{
		search.DecimalMeasure(schema.AgentResourcesCapacity), search.DecimalMeasure(schema.AgentResourcesPrereserved),
		search.DecimalMeasure(schema.AgentResourcesReserved), search.DecimalMeasure(schema.AgentResourcesUsed),
	}
}

func resourceGroups(in []query.Group[agent.ResourceGroupField], withoutNull bool) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidResource("a group takes no interval or time zone")
		}
		switch g.Field {
		case agent.ResourceGroupSlotName:
			out[i] = search.IDGroup(schema.AgentResourcesResourceSlotTypeID)
		case agent.ResourceGroupAgent:
			out[i] = search.IDGroup(schema.AgentResourcesAgentID)
			if withoutNull {
				out[i] = out[i].WithoutNull()
			}
		case agent.ResourceGroupResourceGroup:
			return nil, invalidResource("grouping the agent resources by resource group is not supported")
		default:
			return nil, invalidResource("unknown group field")
		}
	}
	return out, nil
}

func resourceAggregateOrder(in agent.ResourceAggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		p := o.Field
		switch {
		case p.Count:
			ao.By = query.ByCount
		case p.Measure != nil:
			ao.By, ao.Index = p.By, int(*p.Measure)
		case p.Group != nil:
			idx := -1
			for j, g := range in.GroupBy {
				if g.Field == *p.Group {
					idx = j
				}
			}
			if idx < 0 {
				return nil, invalidResource("an order by a group key needs the field in groupBy")
			}
			ao.By, ao.Index = query.ByKey, idx
		default:
			return nil, invalidResource("an order part sets one field")
		}
		out[i] = ao
	}
	return out, nil
}

// slotKeysToNames turns the slot type id key of each group into the slot name.
func (s *Store) slotKeysToNames(ctx context.Context, tx pgx.Tx, by []query.Group[agent.ResourceGroupField], res *query.AggregateResult) error {
	idx := -1
	for i, g := range by {
		if g.Field == agent.ResourceGroupSlotName {
			idx = i
		}
	}
	if idx < 0 {
		return nil
	}
	var ids []uuid.UUID
	for _, g := range res.Groups {
		if k := g.Keys[idx]; k.UUID != nil {
			ids = append(ids, *k.UUID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := s.q.SlotNamesByID(ctx, tx, ids)
	if err != nil {
		return db.TranslateError(err, agent.ResourceType(), errcode.Search)
	}
	names := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		names[r.ID.UUID()] = r.SlotName
	}
	for i := range res.Groups {
		k := &res.Groups[i].Keys[idx]
		if k.UUID == nil {
			continue
		}
		name, ok := names[*k.UUID]
		if !ok {
			return errcode.NewEntity(agent.ResourceType(), errcode.Search, errcode.Internal).WithMsg(fmt.Sprintf("slot type %s has no name", k.UUID))
		}
		k.Text, k.UUID = &name, nil
	}
	return nil
}
