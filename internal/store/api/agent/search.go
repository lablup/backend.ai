package agentstore

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/standard"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch searches the agents of the whole table (a superadmin or a monitor). It reads
// from the standby when the standby replayed the write positions of the request (BEP-1094) and
// records no audit entry. The status and the resources of the page are read by agentRows.Fill.
func (s *Store) GlobalSearch(ctx context.Context, in agent.SearchInput) (query.Result[agent.Agent], error) {
	return standard.GlobalSearch(ctx, s.std, s.rows, in)
}

// ScopedSearch searches the agents of the resource groups of the scope. The permission is asked
// of every scope named (the bit for the agent type in the scope), and one refused scope refuses
// the whole request. A domain, a project or a user reads the agents of the resource groups
// related to it. It reads from the standby when the standby replayed the write positions of the
// request and records no audit entry.
func (s *Store) ScopedSearch(ctx context.Context, scope agent.Scope, in agent.SearchInput) (query.Result[agent.Agent], error) {
	if scope.IsEmpty() {
		return query.Result[agent.Agent]{}, agent.Invalid(errcode.Search, "a scoped search needs at least one scope")
	}
	return pipeline.Read(ctx, s.std.Pipeline, scopedSearchRead{s: s, scope: scope, in: in})
}

// scopedSearchRead is the read of ScopedSearch.
type scopedSearchRead struct {
	s     *Store
	scope agent.Scope
	in    agent.SearchInput
}

func (r scopedSearchRead) Requirement() rbac.Requirement {
	var scopes []entity.RuntimeID
	for _, id := range r.scope.ResourceGroups {
		scopes = append(scopes, id.Runtime())
	}
	for _, id := range r.scope.Domains {
		scopes = append(scopes, id.Runtime())
	}
	for _, id := range r.scope.Projects {
		scopes = append(scopes, id.Runtime())
	}
	for _, id := range r.scope.Users {
		scopes = append(scopes, id.Runtime())
	}
	return rbac.ScopeRequirement{Op: agent.ScopedSearchOperation(), Scopes: scopes}
}

func (scopedSearchRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopedSearchRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[agent.Agent], error) {
	groups, err := r.s.groupsOf(ctx, tx, r.scope)
	if err != nil {
		return query.Result[agent.Agent]{}, err
	}
	var rd readable
	if hasRelation(r.in.Filter) {
		if rd, err = r.s.readableSessions(ctx, tx, groups, currentKernelsOnly(r.in.Filter)); err != nil {
			return query.Result[agent.Agent]{}, err
		}
	}
	q, err := r.s.searchQueryFor(r.in, rd)
	if err != nil {
		return query.Result[agent.Agent]{}, err
	}
	q.Where = search.And(q.Where, search.In(schema.AgentsResourceGroupID, groups))
	res, err := r.s.searcher.Global(ctx, tx, q)
	if err != nil {
		return query.Result[agent.Agent]{}, err
	}
	if err := r.s.fill(ctx, tx, res.Items, errcode.Search); err != nil {
		return query.Result[agent.Agent]{}, err
	}
	return res, nil
}

// groupsOf returns the resource groups a scope reaches: the groups named, and the groups
// related to the domains, the projects and the users named. A group named that does not exist
// is not found.
func (s *Store) groupsOf(ctx context.Context, tx pgx.Tx, scope agent.Scope) ([]entity.ResourceGroupID, error) {
	seen := map[entity.ResourceGroupID]struct{}{}
	var out []entity.ResourceGroupID
	add := func(ids []entity.ResourceGroupID) {
		for _, id := range ids {
			if _, ok := seen[id]; !ok {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
	}
	if len(scope.ResourceGroups) > 0 {
		found, err := s.q.ExistingResourceGroups(ctx, tx, agent.IDs(scope.ResourceGroups))
		if err != nil {
			return nil, db.TranslateError(err, agent.Type(), errcode.Search)
		}
		have := make(map[entity.ResourceGroupID]bool, len(found))
		for _, id := range found {
			have[id] = true
		}
		for _, id := range scope.ResourceGroups {
			if !have[id] {
				return nil, errcode.NewEntity(entity.ResourceGroupKind{}.Type(), errcode.Search, errcode.NotFound)
			}
		}
		add(scope.ResourceGroups)
	}
	if len(scope.Domains) > 0 {
		ids, err := s.q.ResourceGroupsOfDomains(ctx, tx, agent.IDs(scope.Domains))
		if err != nil {
			return nil, db.TranslateError(err, agent.Type(), errcode.Search)
		}
		add(ids)
	}
	if len(scope.Projects) > 0 {
		ids, err := s.q.ResourceGroupsOfProjects(ctx, tx, agent.IDs(scope.Projects))
		if err != nil {
			return nil, db.TranslateError(err, agent.Type(), errcode.Search)
		}
		add(ids)
	}
	if len(scope.Users) > 0 {
		ids, err := s.q.ResourceGroupsOfUsers(ctx, tx, agent.IDs(scope.Users))
		if err != nil {
			return nil, db.TranslateError(err, agent.Type(), errcode.Search)
		}
		add(ids)
	}
	return out, nil
}

// ListUnderGroups reads one page of the agents under each resource group of in.Groups in one
// statement: the filter, the order, the page and the skip apply to each group on its own. The
// permission is asked of each group as a scope (the bit for the agent type), and the list of a
// group the acting user may not read is empty, not an error. It answers one list per group, in
// request order.
func (s *Store) ListUnderGroups(ctx context.Context, in agent.GroupListInput) ([]agent.GroupList, error) {
	return pipeline.ReadScopeEach(ctx, s.std.Pipeline, groupListRead{s: s, in: in})
}

// groupListRead is the read of ListUnderGroups.
type groupListRead struct {
	s  *Store
	in agent.GroupListInput
}

func (groupListRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: agent.GroupListOperation()}
}

func (groupListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r groupListRead) Parents() []entity.ResourceGroupID { return r.in.Groups }

func (groupListRead) Empty(parent entity.ResourceGroupID) agent.GroupList {
	return agent.GroupList{GroupID: parent, Page: query.Result[agent.Agent]{Items: []agent.Agent{}}}
}

func (r groupListRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]agent.GroupList, error) {
	s := r.s
	parents := make([]entity.ResourceGroupID, len(g.Scopes))
	for i, sc := range g.Scopes {
		id, err := entity.As[entity.ResourceGroupKind](sc)
		if err != nil {
			return nil, errcode.NewEntity(agent.Type(), errcode.Search, errcode.Internal).Wrap(err)
		}
		parents[i] = id
	}
	if hasRelation(r.in.Filter) {
		return nil, invalidSearch(relationRefused)
	}
	q, err := s.searchQuery(r.in.SearchInput)
	if err != nil {
		return nil, err
	}
	pages, err := search.Partitioned(ctx, s.searcher, tx, search.Partition[agent.Agent, entity.ResourceGroupID]{
		Parents:   parents,
		Column:    schema.AgentsResourceGroupID,
		Query:     q,
		ParentKey: agentGroup{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]agent.GroupList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[agent.Agent]{Items: []agent.Agent{}}
		}
		if err := s.fill(ctx, tx, page.Items, errcode.Search); err != nil {
			return nil, err
		}
		out[i] = agent.GroupList{GroupID: p, Page: page}
	}
	return out, nil
}

// agentGroup names the resource group of an agent row of a partitioned search.
type agentGroup struct{}

func (agentGroup) ParentOf(a agent.Agent) entity.ResourceGroupID { return a.ResourceGroupID }

// searchQuery is the query of a search input: the order and the columns.
func (s *Store) searchQuery(in agent.SearchInput) (search.Query, error) {
	return s.searchQueryFor(in, readable{})
}

// searchQueryFor is searchQuery with the sessions that the relations of the filter may read.
func (s *Store) searchQueryFor(in agent.SearchInput, r readable) (search.Query, error) {
	order, err := search.Resolve(s.spec, s.orders, in.Order)
	if err != nil {
		return search.Query{}, err
	}
	return search.Query{Where: filterCondOf(in.Filter, r), Order: order, Page: in.Page, Columns: searchColumns(), Skip: in.Skip}, nil
}

// searchColumns are the columns scanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.AgentsID, schema.AgentsName, schema.AgentsResourceGroupID, schema.AgentsSchedulable,
		schema.AgentsFirstContactAt, schema.AgentsRegion, schema.AgentsAddr, schema.AgentsPublicHost,
		schema.AgentsArchitecture, schema.AgentsVersion, schema.AgentsComputePlugins,
		schema.AgentsCreatedAt, schema.AgentsUpdatedAt,
	}
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f agent.Filter) search.Cond { return filterCondOf(f, readable{}) }

// filterCondOf is filterCond with the sessions that the relations of the filter may read.
func filterCondOf(f agent.Filter, r readable) search.Cond { return newFilters(r).Cond(f) }

// newFilters declares the filter of the agents. r limits the rows the relation filters see, so
// a request builds its own declaration.
func newFilters(r readable) search.FilterSpec[agent.Filter] {
	type F = agent.Filter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			search.UUIDField(schema.AgentsID, func(f F) *query.UUIDFilter { return f.EntityID }),
			search.StringField(schema.AgentsName, func(f F) *query.StringFilter { return f.Name }),
			func(f F) search.Cond {
				if f.Status == nil {
					return search.Cond{}
				}
				return statusCond(*f.Status)
			},
			func(f F) search.Cond {
				if f.Schedulable == nil {
					return search.Cond{}
				}
				return search.Eq(schema.AgentsSchedulable, *f.Schedulable)
			},
			search.UUIDField(schema.AgentsResourceGroupID, func(f F) *query.UUIDFilter { return f.ResourceGroupID }),
			search.StringField(schema.AgentsArchitecture, func(f F) *query.StringFilter { return f.Architecture }),
			search.NullableStringField(schema.AgentsRegion, func(f F) *query.StringFilter { return f.Region }),
			search.LabelsField(agent.Type(), func(f F) *query.EntityLabelRelationFilter { return f.Labels }),
			func(f F) search.Cond {
				if f.Sessions == nil {
					return search.Cond{}
				}
				return sessionRelation(r).Cond(*f.Sessions)
			},
			func(f F) search.Cond {
				if f.Kernels == nil {
					return search.Cond{}
				}
				return kernelRelationCond(*f.Kernels, r)
			},
		},
		Nested: func(f F) search.Nested[F] {
			return search.Nested[F]{And: f.And, Or: f.Or, Not: f.Not}
		},
	}
}

// hasState is the condition that the agent has the runtime object in the state.
func hasState(state agent.Status) search.Cond {
	return search.Exists(schema.RuntimeObjectsTargetID, search.And(
		search.Eq(schema.RuntimeObjectsTargetType, "agent"),
		search.Eq(schema.RuntimeObjectsObservedState, string(state)),
	))
}

// statusCond turns the status filter into a condition on the runtime object of the agent.
func statusCond(f query.EnumFilter[agent.Status]) search.Cond {
	var cs []search.Cond
	anyOf := func(vs []agent.Status) search.Cond {
		out := make([]search.Cond, len(vs))
		for i, v := range vs {
			out[i] = hasState(v)
		}
		return search.Or(out...)
	}
	if f.Equals != nil {
		cs = append(cs, hasState(*f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, search.Not(hasState(*f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(anyOf(f.NotIn)))
	}
	return search.And(cs...)
}

// idCond turns a UUID filter on the id column col into a condition.
func idCond[K entity.Kind](col schema.Col[entity.ID[K]], f query.UUIDFilter) search.Cond {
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
		cs = append(cs, search.Not(search.Eq(col, entity.NewID[K](*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, search.Or(eqs(f.In)...))
	}
	if f.NotIn != nil {
		cs = append(cs, search.Not(search.Or(eqs(f.NotIn)...)))
	}
	return search.And(cs...)
}

// GlobalAggregate counts the agents of the whole table, in total and for each group. Its
// requirement is a GlobalRequirement, so the caller is not restricted and the relation filters
// read every row. The filter is that of GlobalSearch, so the count of the total is the total of
// a search with the same filter.
func (s *Store) GlobalAggregate(ctx context.Context, in agent.AggregateInput) (query.AggregateResult, error) {
	return pipeline.Read(ctx, s.std.Pipeline, aggregateRead{s: s, in: in})
}

// aggregateRead is the read of GlobalAggregate.
type aggregateRead struct {
	s  *Store
	in agent.AggregateInput
}

func (aggregateRead) Requirement() rbac.Requirement {
	return rbac.GlobalRequirement{Op: agent.AggregateOperation()}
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
		Where: filterCond(r.in.Filter), Groups: groups, Order: order, Limit: r.in.Limit,
	})
}

func invalidSearch(msg string) error {
	return errcode.NewEntity(agent.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

func aggregateGroups(in []query.Group[agent.GroupField], withoutNull bool) ([]search.Group, error) {
	out := make([]search.Group, len(in))
	for i, g := range in {
		if g.Interval != nil || g.Timezone != nil {
			return nil, invalidSearch("a group takes no interval or time zone")
		}
		switch g.Field {
		case agent.GroupStatus:
			out[i] = search.ToManyGroup(schema.RuntimeObjectsTargetID, search.TextGroup(schema.RuntimeObjectsObservedState))
		case agent.GroupResourceGroup:
			out[i] = search.IDGroup(schema.AgentsResourceGroupID)
		case agent.GroupSchedulable:
			out[i] = search.BoolGroup(schema.AgentsSchedulable)
		case agent.GroupArchitecture:
			out[i] = search.TextGroup(schema.AgentsArchitecture)
		default:
			return nil, invalidSearch("unknown group field")
		}
		if withoutNull {
			out[i] = out[i].WithoutNull()
		}
	}
	return out, nil
}

// aggregateOrder maps the order parts of a request to the order keys of the framework. A key
// part needs its field in the group list.
func aggregateOrder(in agent.AggregateInput) ([]query.AggregateOrder, error) {
	if in.Order == nil {
		return nil, nil
	}
	out := make([]query.AggregateOrder, len(in.Order))
	for i, o := range in.Order {
		ao := query.AggregateOrder{Direction: o.Direction}
		if o.Field == agent.PartCount {
			ao.By = query.ByCount
			out[i] = ao
			continue
		}
		field, ok := partField(o.Field)
		if !ok {
			return nil, invalidSearch("unknown order part")
		}
		ao.By = query.ByKey
		idx := -1
		for j, g := range in.GroupBy {
			if g.Field == field {
				idx = j
			}
		}
		if idx < 0 {
			return nil, invalidSearch("an order by a group key needs the field in groupBy")
		}
		ao.Index = idx
		out[i] = ao
	}
	return out, nil
}

func partField(p agent.AggregatePart) (agent.GroupField, bool) {
	switch p {
	case agent.PartStatus:
		return agent.GroupStatus, true
	case agent.PartResourceGroup:
		return agent.GroupResourceGroup, true
	case agent.PartSchedulable:
		return agent.GroupSchedulable, true
	case agent.PartArchitecture:
		return agent.GroupArchitecture, true
	case agent.PartCount:
		return 0, false
	}
	return 0, false
}
