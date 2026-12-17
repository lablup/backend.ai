package resolver

import (
	"context"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// agentResourceResolvers is the part of the Resolver the AgentResource resolvers read. The Ops
// are those of the Agent (agentResolvers), so it has no field and no node loader: an agent
// resource is read through its agent.
type agentResourceResolvers struct{}

func (*agentResourceResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

func agentResourcePage(res query.Result[agent.Resource]) *gen.AgentResourcePage {
	out := &gen.AgentResourcePage{Items: make([]*gen.AgentResource, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, agentResourceNode(v))
	}
	return out
}

func agentResourceOrders(keys []*gen.AgentResourceOrderBy) []query.Order[agent.ResourceOrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[agent.ResourceOrderField], 0, len(keys))
	for _, k := range keys {
		if k.SlotName != nil {
			out = append(out, query.Order[agent.ResourceOrderField]{Field: agent.ResourceOrderSlotName, Direction: orderDirection(*k.SlotName)})
		}
	}
	return out
}

// agentResourceFields are the fields the three filters of the agent resource share.
type agentResourceFields struct {
	FieldID         *gen.UUIDFilter
	SlotName        *gen.StringFilter
	AgentID         *gen.UUIDFilter
	ResourceGroupID *gen.UUIDFilter
	Status          *gen.AgentStatusEnumFilter
	Schedulable     *bool
	Capacity        *gen.DecimalFilter
	Prereserved     *gen.DecimalFilter
	Reserved        *gen.DecimalFilter
	Used            *gen.DecimalFilter
}

func agentResourceBaseFilter(f agentResourceFields) agent.ResourceFilter {
	return agent.ResourceFilter{
		FieldID: uuidFilter(f.FieldID), SlotName: stringFilter(f.SlotName), AgentID: uuidFilter(f.AgentID),
		ResourceGroupID: uuidFilter(f.ResourceGroupID), Status: agentStatusFilter(f.Status), Schedulable: f.Schedulable,
		Capacity: decimalFilter(f.Capacity), Prereserved: decimalFilter(f.Prereserved),
		Reserved: decimalFilter(f.Reserved), Used: decimalFilter(f.Used),
	}
}

func agentResourceAdminFilter(f gen.AdminAgentResourceFilter) agent.ResourceFilter {
	out := agentResourceBaseFilter(agentResourceFields{
		FieldID: f.FieldID, SlotName: f.SlotName, AgentID: f.AgentID, ResourceGroupID: f.ResourceGroupID, Status: f.Status,
		Schedulable: f.Schedulable, Capacity: f.Capacity, Prereserved: f.Prereserved, Reserved: f.Reserved, Used: f.Used,
	})
	out.And, out.Or, out.Not = nestedAdminResourceFilters(f.And), nestedAdminResourceFilters(f.Or), nestedAdminResourceFilters(f.Not)
	return out
}

func nestedAdminResourceFilters(list []*gen.AdminAgentResourceFilter) []agent.ResourceFilter {
	if list == nil {
		return nil
	}
	out := make([]agent.ResourceFilter, len(list))
	for i, f := range list {
		out[i] = agentResourceAdminFilter(*f)
	}
	return out
}

func agentResourceScopedFilter(f gen.ScopedAgentResourceFilter) agent.ResourceFilter {
	out := agentResourceBaseFilter(agentResourceFields{
		FieldID: f.FieldID, SlotName: f.SlotName, AgentID: f.AgentID, ResourceGroupID: f.ResourceGroupID, Status: f.Status,
		Schedulable: f.Schedulable, Capacity: f.Capacity, Prereserved: f.Prereserved, Reserved: f.Reserved, Used: f.Used,
	})
	out.And, out.Or, out.Not = nestedScopedResourceFilters(f.And), nestedScopedResourceFilters(f.Or), nestedScopedResourceFilters(f.Not)
	return out
}

func nestedScopedResourceFilters(list []*gen.ScopedAgentResourceFilter) []agent.ResourceFilter {
	if list == nil {
		return nil
	}
	out := make([]agent.ResourceFilter, len(list))
	for i, f := range list {
		out[i] = agentResourceScopedFilter(*f)
	}
	return out
}

func agentResourceSearchInput(ctx context.Context, limit, offset *int, orderBy []*gen.AgentResourceOrderBy) (agent.ResourceSearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return agent.ResourceSearchInput{}, err
	}
	in := agent.ResourceSearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = agentResourceOrders(orderBy)
	}
	return in, nil
}

func agentResourceGroups(g *gen.AgentResourceGroupBy) (groups []query.Group[agent.ResourceGroupField], withoutNull bool) {
	if g == nil {
		return nil, false
	}
	if g.SlotName != nil {
		groups = append(groups, query.Group[agent.ResourceGroupField]{Field: agent.ResourceGroupSlotName})
	}
	if g.AgentID != nil {
		groups = append(groups, query.Group[agent.ResourceGroupField]{Field: agent.ResourceGroupAgent})
		withoutNull = g.AgentID.IncludeNull != nil && !*g.AgentID.IncludeNull
	}
	if g.ResourceGroupID != nil {
		groups = append(groups, query.Group[agent.ResourceGroupField]{Field: agent.ResourceGroupResourceGroup})
	}
	return groups, withoutNull
}

func agentResourceAggregateOrders(keys []*gen.AgentResourceAggregateOrderBy) []query.Order[agent.ResourceAggregatePart] {
	group := func(f agent.ResourceGroupField) agent.ResourceAggregatePart {
		return agent.ResourceAggregatePart{Group: &f}
	}
	measure := func(m agent.ResourceMeasure, by query.AggregateBy) agent.ResourceAggregatePart {
		return agent.ResourceAggregatePart{Measure: &m, By: by}
	}
	if keys == nil {
		return nil
	}
	out := make([]query.Order[agent.ResourceAggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part agent.ResourceAggregatePart
			dir  *gen.OrderDirection
		}{
			{group(agent.ResourceGroupSlotName), k.SlotName}, {group(agent.ResourceGroupAgent), k.AgentID},
			{group(agent.ResourceGroupResourceGroup), k.ResourceGroupID}, {agent.ResourceAggregatePart{Count: true}, k.Count},
			{measure(agent.MeasureCapacity, query.BySum), k.CapacitySum}, {measure(agent.MeasureCapacity, query.ByMin), k.CapacityMin},
			{measure(agent.MeasureCapacity, query.ByMax), k.CapacityMax},
			{measure(agent.MeasurePrereserved, query.BySum), k.PrereservedSum}, {measure(agent.MeasurePrereserved, query.ByMin), k.PrereservedMin},
			{measure(agent.MeasurePrereserved, query.ByMax), k.PrereservedMax},
			{measure(agent.MeasureReserved, query.BySum), k.ReservedSum}, {measure(agent.MeasureReserved, query.ByMin), k.ReservedMin},
			{measure(agent.MeasureReserved, query.ByMax), k.ReservedMax},
			{measure(agent.MeasureUsed, query.BySum), k.UsedSum}, {measure(agent.MeasureUsed, query.ByMin), k.UsedMin},
			{measure(agent.MeasureUsed, query.ByMax), k.UsedMax},
		} {
			if e.dir != nil {
				out = append(out, query.Order[agent.ResourceAggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func aggregateDecimal(v query.DecimalValue) *gen.AggregateDecimal {
	text := func(d *query.Decimal) *string {
		if d == nil {
			return nil
		}
		s := string(*d)
		return &s
	}
	return &gen.AggregateDecimal{Count: v.Count, Sum: text(v.Sum), Min: text(v.Min), Max: text(v.Max)}
}

func agentResourceValues(v query.AggregateValues) *gen.AgentResourceAggregateValues {
	out := &gen.AgentResourceAggregateValues{Count: v.Count}
	if len(v.Decimals) > int(agent.MeasureUsed) {
		out.Capacity, out.Prereserved = aggregateDecimal(v.Decimals[agent.MeasureCapacity]), aggregateDecimal(v.Decimals[agent.MeasurePrereserved])
		out.Reserved, out.Used = aggregateDecimal(v.Decimals[agent.MeasureReserved]), aggregateDecimal(v.Decimals[agent.MeasureUsed])
	}
	return out
}

func agentResourceGroupsOut(groups []query.Group[agent.ResourceGroupField], res query.AggregateResult) []*gen.AgentResourceAggregateGroup {
	out := make([]*gen.AgentResourceAggregateGroup, 0, len(res.Groups))
	for _, g := range res.Groups {
		key := &gen.AgentResourceGroupKey{}
		for i, f := range groups {
			k := g.Keys[i]
			switch f.Field {
			case agent.ResourceGroupSlotName:
				key.SlotName = k.Text
			case agent.ResourceGroupAgent:
				key.AgentID = k.UUID
			case agent.ResourceGroupResourceGroup:
				key.ResourceGroupID = k.UUID
			}
		}
		v := agentResourceValues(g.Values)
		out = append(out, &gen.AgentResourceAggregateGroup{
			Key: key, Count: g.Values.Count, Capacity: v.Capacity, Prereserved: v.Prereserved, Reserved: v.Reserved, Used: v.Used,
		})
	}
	return out
}

func agentResourceAggregate(groups []query.Group[agent.ResourceGroupField], res query.AggregateResult) *gen.AgentResourceAggregate {
	return &gen.AgentResourceAggregate{Total: agentResourceValues(res.Total), Groups: agentResourceGroupsOut(groups, res)}
}

// scopedAgentResourceAggregates answers one entry for each scope: the values, or the reason the
// scope could not be answered.
func scopedAgentResourceAggregates(groups []query.Group[agent.ResourceGroupField], list []agent.ScopedResourceAggregate) []*gen.ScopedAgentResourceAggregate {
	out := make([]*gen.ScopedAgentResourceAggregate, len(list))
	for i, e := range list {
		ref := &gen.AgentResourceScopeRef{}
		if e.Scope.Agent != nil {
			ref.Type, ref.ID = "agent", e.Scope.Agent.UUID()
		} else if e.Scope.ResourceGroup != nil {
			ref.Type, ref.ID = "resource_group", e.Scope.ResourceGroup.UUID()
		}
		entry := &gen.ScopedAgentResourceAggregate{Scope: ref, Groups: []*gen.AgentResourceAggregateGroup{}}
		if e.Err != nil {
			msg := agentapi.FailureMessage(e.Err)
			entry.Error = &msg
		} else {
			entry.Total = agentResourceValues(e.Result.Total)
			entry.Groups = agentResourceGroupsOut(groups, e.Result)
		}
		out[i] = entry
	}
	return out
}
