package resolver

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// agentResolvers is the part of the Resolver the Agent resolvers read: its Ops field and, in
// addNodeLoaders, its node loader.
type agentResolvers struct {
	// Agents runs the operations of the Agent and of its resources.
	Agents agentapi.Ops
}

func (*agentResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[agentTypeName] = dataloadgen.NewLoader(r.agentNodes, opts...)
	nodes[agentDeviceTypeName] = dataloadgen.NewLoader(r.agentDeviceNodes, opts...)
}

// UseAgents gives the resolver the Ops of the Agents.
func (r *Resolver) UseAgents(ops agentapi.Ops) { r.Agents = ops }

// agentTypeName is the GraphQL type name of an agent, the type name of its Relay id.
const agentTypeName = "Agent"

// agentResourceTypeName is the GraphQL type name of an agent resource.
const agentResourceTypeName = "AgentResource"

func agentID(id uuid.UUID) entity.AgentID { return entity.NewID[entity.AgentKind](id) }

func agentIDs(ids []uuid.UUID) []entity.AgentID {
	out := make([]entity.AgentID, len(ids))
	for i, id := range ids {
		out[i] = agentID(id)
	}
	return out
}

func agentStatusOut(s agent.Status) gen.AgentStatus {
	return gen.AgentStatus(strings.ToUpper(string(s)))
}

func agentResourceNode(v agent.Resource) *gen.AgentResource {
	return &gen.AgentResource{
		ID: compat.EncodeRelayID(agentResourceTypeName, v.ID.UUID()), FieldID: v.ID.UUID(), AgentID: v.AgentID.UUID(),
		SlotName: v.SlotName, Capacity: scalar.Decimal(v.Capacity), Prereserved: scalar.Decimal(v.Prereserved),
		Reserved: scalar.Decimal(v.Reserved), Used: scalar.Decimal(v.Used), Free: scalar.Decimal(v.Free),
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
}

func agentNode(v agent.Agent) *gen.Agent {
	out := &gen.Agent{
		ID: compat.EncodeID(agentTypeName, v.ID), EntityID: v.ID.UUID(), Name: v.Name,
		ResourceGroupID: v.ResourceGroupID.UUID(), Schedulable: v.Schedulable, Status: agentStatusOut(v.Status),
		FirstContactAt: v.FirstContactAt, Region: v.Region, Addr: v.Addr, PublicHost: v.PublicHost,
		Architecture: v.Architecture, Version: v.Version, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		ComputePlugins: make([]*gen.AgentComputePlugin, len(v.ComputePlugins)),
		Resources:      make([]*gen.AgentResource, len(v.Resources)),
	}
	for i, p := range v.ComputePlugins {
		out.ComputePlugins[i] = &gen.AgentComputePlugin{PluginName: p.Name, Value: p.Value}
	}
	for i, res := range v.Resources {
		out.Resources[i] = agentResourceNode(res)
	}
	return out
}

func agentPage(res query.Result[agent.Agent]) *gen.AgentPage {
	out := &gen.AgentPage{Items: make([]*gen.Agent, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, agentNode(v))
	}
	return out
}

func agentPayload(res query.Partial[entity.AgentID, agent.Agent]) *gen.PartialBulkAgentPayload {
	out := &gen.PartialBulkAgentPayload{
		Successes: make([]*gen.Agent, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, agentNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: agentapi.FailureMessage(f.Err)})
	}
	return out
}

func agentUpdateInput(in gen.UpdateAgentInput) agent.UpdateInput {
	return agent.UpdateInput{Schedulable: in.Schedulable}
}

func agentOrders(keys []*gen.AgentOrderBy) []query.Order[agent.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[agent.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[agent.OrderField]{Field: agent.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[agent.OrderField]{Field: agent.OrderName, Direction: orderDirection(*k.Name)})
		case k.FirstContactAt != nil:
			out = append(out, query.Order[agent.OrderField]{Field: agent.OrderFirstContactAt, Direction: orderDirection(*k.FirstContactAt)})
		}
	}
	return out
}

func agentStatusFilter(f *gen.AgentStatusEnumFilter) *query.EnumFilter[agent.Status] {
	if f == nil {
		return nil
	}
	return enumFilter[gen.AgentStatus, agent.Status](f.Equals, f.NotEquals, f.In, f.NotIn)
}

func agentBaseFilter(f gen.AgentFilter) agent.Filter {
	return agent.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), Status: agentStatusFilter(f.Status),
		Schedulable: f.Schedulable, ResourceGroupID: uuidFilter(f.ResourceGroupID),
		Architecture: stringFilter(f.Architecture), Region: stringFilter(f.Region),
	}
}

func agentAdminFilter(f gen.AdminAgentFilter) (agent.Filter, error) {
	out := agentBaseFilter(gen.AgentFilter{
		EntityID: f.EntityID, Name: f.Name, Status: f.Status, Schedulable: f.Schedulable,
		ResourceGroupID: f.ResourceGroupID, Architecture: f.Architecture, Region: f.Region,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	var err error
	if out.Sessions, err = agentSessionRelationFilter(f.Sessions); err != nil {
		return out, err
	}
	if out.Kernels, err = agentKernelRelationFilter(f.Kernels); err != nil {
		return out, err
	}
	if out.And, err = nestedAgentAdminFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedAgentAdminFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nestedAgentAdminFilters(f.Not)
	return out, err
}

func nestedAgentAdminFilters(list []*gen.AdminAgentFilter) ([]agent.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]agent.Filter, len(list))
	for i, f := range list {
		v, err := agentAdminFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func agentScopedFilter(f gen.ScopedAgentFilter) (agent.Filter, error) {
	out := agentBaseFilter(gen.AgentFilter{
		EntityID: f.EntityID, Name: f.Name, Status: f.Status, Schedulable: f.Schedulable,
		ResourceGroupID: f.ResourceGroupID, Architecture: f.Architecture, Region: f.Region,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	var err error
	if out.Sessions, err = agentSessionRelationFilter(f.Sessions); err != nil {
		return out, err
	}
	if out.Kernels, err = agentKernelRelationFilter(f.Kernels); err != nil {
		return out, err
	}
	if out.And, err = nestedAgentScopedFilters(f.And); err != nil {
		return out, err
	}
	if out.Or, err = nestedAgentScopedFilters(f.Or); err != nil {
		return out, err
	}
	out.Not, err = nestedAgentScopedFilters(f.Not)
	return out, err
}

func nestedAgentScopedFilters(list []*gen.ScopedAgentFilter) ([]agent.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]agent.Filter, len(list))
	for i, f := range list {
		v, err := agentScopedFilter(*f)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

// agentSearchInput returns the page, the order and the skip of an agent search.
func agentSearchInput(ctx context.Context, limit, offset *int, orderBy []*gen.AgentOrderBy) (agent.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return agent.SearchInput{}, err
	}
	in := agent.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = agentOrders(orderBy)
	}
	return in, nil
}

func agentGroups(g *gen.AgentGroupBy) (groups []query.Group[agent.GroupField], withoutNull bool, err error) {
	if g == nil {
		return nil, false, nil
	}
	if g.Status != nil {
		if g.Status.IncludeEmpty != nil && *g.Status.IncludeEmpty {
			return nil, false, agentapi.InvalidFilter(agentapi.UnsupportedIncludeEmpty)
		}
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupStatus})
	}
	if g.ResourceGroupID != nil {
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupResourceGroup})
		withoutNull = g.ResourceGroupID.IncludeNull != nil && !*g.ResourceGroupID.IncludeNull
	}
	if g.Schedulable != nil {
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupSchedulable})
	}
	if g.Architecture != nil {
		groups = append(groups, query.Group[agent.GroupField]{Field: agent.GroupArchitecture})
	}
	return groups, withoutNull, nil
}

func agentAggregateOrders(keys []*gen.AgentAggregateOrderBy) []query.Order[agent.AggregatePart] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[agent.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part agent.AggregatePart
			dir  *gen.OrderDirection
		}{{agent.PartStatus, k.Status}, {agent.PartResourceGroup, k.ResourceGroupID}, {agent.PartSchedulable, k.Schedulable},
			{agent.PartArchitecture, k.Architecture}, {agent.PartCount, k.Count}} {
			if e.dir != nil {
				out = append(out, query.Order[agent.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func agentAggregate(groups []query.Group[agent.GroupField], res query.AggregateResult) *gen.AgentAggregate {
	out := &gen.AgentAggregate{
		Total:  &gen.AgentAggregateValues{Count: res.Total.Count},
		Groups: make([]*gen.AgentAggregateGroup, 0, len(res.Groups)),
	}
	for _, g := range res.Groups {
		key := &gen.AgentGroupKey{}
		for i, f := range groups {
			k := g.Keys[i]
			switch f.Field {
			case agent.GroupStatus:
				if k.Text != nil {
					s := agentStatusOut(agent.Status(*k.Text))
					key.Status = &s
				}
			case agent.GroupResourceGroup:
				key.ResourceGroupID = k.UUID
			case agent.GroupSchedulable:
				key.Schedulable = k.Bool
			case agent.GroupArchitecture:
				key.Architecture = k.Text
			}
		}
		out.Groups = append(out.Groups, &gen.AgentAggregateGroup{Key: key, Count: g.Values.Count})
	}
	return out
}

// agentNodes is the batch function of the Agent loader: it reads the agents of keys in one bulk
// get and answers one node per key, in the order of keys. One that is missing or unreadable, and
// a key that is not of a row, is a nil node.
func (r *Resolver) agentNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.AgentID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, agentID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.Agents.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.Agent, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = agentNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// agentPageOf returns the page of the agents under the resource group, from one list of the
// group. The list of a group the acting user may not read is empty.
func (r *Resolver) agentPageOf(ctx context.Context, group uuid.UUID, filter *gen.AgentFilter, orderBy []*gen.AgentOrderBy, limit, offset *int) (*gen.AgentPage, error) {
	in, err := agentSearchInput(ctx, limit, offset, orderBy)
	if err != nil {
		return nil, err
	}
	if filter != nil {
		in.Filter = agentBaseFilter(*filter)
	}
	lists, err := r.Agents.ListUnderGroups(ctx, agent.GroupListInput{Groups: []entity.ResourceGroupID{resourceGroupID(group)}, SearchInput: in})
	if err != nil {
		return nil, err
	}
	if len(lists) == 0 {
		return agentPage(query.Result[agent.Agent]{}), nil
	}
	return agentPage(lists[0].Page), nil
}

// agentInstalledImages returns the page of the images installed on the agent, searched through
// the image Ops with the filter, the order and the page.
func (r *Resolver) agentInstalledImages(ctx context.Context, id uuid.UUID, filter *gen.ImageFilter, orderBy []*gen.ImageOrderBy, limit, offset *int) (*gen.ImagePage, error) {
	in, err := imageSearchInput(ctx, orderBy, limit, offset)
	if err != nil {
		return nil, err
	}
	if filter != nil {
		in.Filter = plainImageFilter(*filter)
	}
	res, err := r.Images.SearchInstalled(ctx, agentID(id), in)
	if err != nil {
		return nil, err
	}
	return imagePage(res), nil
}

// imageInstalledAgents returns the page of the agents an image is installed on. Reading them
// needs the global agent search, and a user without it gets an empty page.
func (r *Resolver) imageInstalledAgents(ctx context.Context, id entity.ImageID, page query.Page) (*gen.AgentPage, error) {
	res, err := r.Agents.InstalledAgents(ctx, id, page)
	if errors.Is(err, errcode.Forbidden) {
		return agentPage(query.Result[agent.Agent]{}), nil
	}
	if err != nil {
		return nil, err
	}
	return agentPage(res), nil
}
