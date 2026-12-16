package agentresourcesrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/agentresources/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/agent"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops agentapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, stores agentapi.Stores, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: stores.Agents}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// AdminSearchAgentResources reads one page of the agent resources of every agent.
func (h *Handler) AdminSearchAgentResources(ctx context.Context, req gen.AdminSearchAgentResourcesRequestObject) (gen.AdminSearchAgentResourcesResponseObject, error) {
	var in agent.ResourceSearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.ResourceGlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchAgentResources200JSONResponse(resourcePage(res)), nil
}

// ScopedSearchAgentResources reads one page of the agent resources of the agents named.
func (h *Handler) ScopedSearchAgentResources(ctx context.Context, req gen.ScopedSearchAgentResourcesRequestObject) (gen.ScopedSearchAgentResourcesResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	agents := make([]entity.AgentID, len(b.Scope.AgentIds))
	for i, id := range b.Scope.AgentIds {
		agents[i] = entity.NewID[entity.AgentKind](id)
	}
	res, err := h.ops.ResourceScopedSearch(ctx, agent.ResourceScopedSearchInput{Agents: agents, ResourceSearchInput: in})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchAgentResources200JSONResponse(resourcePage(res)), nil
}

// AdminAggregateAgentResources sums the agent resources in total and for each group.
func (h *Handler) AdminAggregateAgentResources(ctx context.Context, req gen.AdminAggregateAgentResourcesRequestObject) (gen.AdminAggregateAgentResourcesResponseObject, error) {
	in := agent.ResourceAggregateInput{}
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		var err error
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		in.GroupBy, in.WithoutNull = groupsIn(b.GroupBy)
		if b.OrderBy != nil {
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.ResourceGlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateAgentResources200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// ScopedAggregateAgentResources sums the agent resources of each scope. A scope that cannot be
// answered has the reason in its entry, and the others are still answered.
func (h *Handler) ScopedAggregateAgentResources(ctx context.Context, req gen.ScopedAggregateAgentResourcesRequestObject) (gen.ScopedAggregateAgentResourcesResponseObject, error) {
	b := req.Body
	in := agent.ScopedResourceAggregateInput{Scopes: make([]agent.ResourceScope, len(b.Scope)), ResourceAggregateInput: agent.ResourceAggregateInput{Limit: b.Limit}}
	for i, sc := range b.Scope {
		if sc.ResourceGroupId != nil {
			in.Scopes[i].ResourceGroup = new(entity.NewID[entity.ResourceGroupKind](*sc.ResourceGroupId))
		}
		if sc.AgentId != nil {
			in.Scopes[i].Agent = new(entity.NewID[entity.AgentKind](*sc.AgentId))
		}
	}
	var err error
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	in.GroupBy, in.WithoutNull = groupsIn(b.GroupBy)
	if b.OrderBy != nil {
		if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ResourceScopedAggregates(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ScopedAgentResourceAggregateList{Items: make([]gen.ScopedAgentResourceAggregate, len(res))}
	for i, e := range res {
		ref := gen.AgentResourceScopeRef{}
		if e.Scope.Agent != nil {
			ref.Type, ref.Id = "agent", e.Scope.Agent.UUID()
		} else if e.Scope.ResourceGroup != nil {
			ref.Type, ref.Id = "resource_group", e.Scope.ResourceGroup.UUID()
		}
		entry := gen.ScopedAgentResourceAggregate{Scope: ref, Groups: []gen.AgentResourceAggregateGroup{}}
		if e.Err != nil {
			msg := agentapi.FailureMessage(e.Err)
			entry.Error = &msg
		} else {
			agg := aggregateResult(in.GroupBy, e.Result)
			entry.Total, entry.Groups = &agg.Total, agg.Groups
		}
		out.Items[i] = entry
	}
	return gen.ScopedAggregateAgentResources200JSONResponse(out), nil
}

func resourceResponse(r agent.Resource) gen.AgentResource {
	return gen.AgentResource{
		Id: r.ID.UUID(), AgentId: r.AgentID.UUID(), SlotName: r.SlotName, Capacity: r.Capacity, Prereserved: r.Prereserved,
		Reserved: r.Reserved, Used: r.Used, Free: r.Free, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func resourcePage(res query.Result[agent.Resource]) gen.AgentResourcePage {
	out := gen.AgentResourcePage{Items: make([]gen.AgentResource, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, resourceResponse(v))
	}
	return out
}

func searchInput(limit, offset *int, orderBy *[]gen.AgentResourceOrderBy) (agent.ResourceSearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return agent.ResourceSearchInput{}, err
	}
	in := agent.ResourceSearchInput{Page: page}
	if orderBy != nil {
		for _, k := range *orderBy {
			if k.SlotName == nil {
				continue
			}
			d, err := restfilter.Direction(agentapi.InvalidFilter, *k.SlotName)
			if err != nil {
				return in, err
			}
			in.Order = append(in.Order, query.Order[agent.ResourceOrderField]{Field: agent.ResourceOrderSlotName, Direction: d})
		}
	}
	return in, nil
}

func groupsIn(g *gen.AgentResourceGroupBy) (groups []query.Group[agent.ResourceGroupField], withoutNull bool) {
	if g == nil {
		return nil, false
	}
	if g.SlotName != nil {
		groups = append(groups, query.Group[agent.ResourceGroupField]{Field: agent.ResourceGroupSlotName})
	}
	if g.AgentId != nil {
		groups = append(groups, query.Group[agent.ResourceGroupField]{Field: agent.ResourceGroupAgent})
		withoutNull = g.AgentId.IncludeNull != nil && !*g.AgentId.IncludeNull
	}
	if g.ResourceGroupId != nil {
		groups = append(groups, query.Group[agent.ResourceGroupField]{Field: agent.ResourceGroupResourceGroup})
	}
	return groups, withoutNull
}

func aggregateOrders(keys []gen.AgentResourceAggregateOrderBy) ([]query.Order[agent.ResourceAggregatePart], error) {
	group := func(f agent.ResourceGroupField) agent.ResourceAggregatePart {
		return agent.ResourceAggregatePart{Group: &f}
	}
	measure := func(m agent.ResourceMeasure, by query.AggregateBy) agent.ResourceAggregatePart {
		return agent.ResourceAggregatePart{Measure: &m, By: by}
	}
	var out []query.Order[agent.ResourceAggregatePart]
	for _, k := range keys {
		for _, e := range []struct {
			part agent.ResourceAggregatePart
			dir  *gen.OrderDirection
		}{
			{group(agent.ResourceGroupSlotName), k.SlotName}, {group(agent.ResourceGroupAgent), k.AgentId},
			{group(agent.ResourceGroupResourceGroup), k.ResourceGroupId}, {agent.ResourceAggregatePart{Count: true}, k.Count},
			{measure(agent.MeasureCapacity, query.BySum), k.CapacitySum}, {measure(agent.MeasureCapacity, query.ByMin), k.CapacityMin},
			{measure(agent.MeasureCapacity, query.ByMax), k.CapacityMax},
			{measure(agent.MeasurePrereserved, query.BySum), k.PrereservedSum}, {measure(agent.MeasurePrereserved, query.ByMin), k.PrereservedMin},
			{measure(agent.MeasurePrereserved, query.ByMax), k.PrereservedMax},
			{measure(agent.MeasureReserved, query.BySum), k.ReservedSum}, {measure(agent.MeasureReserved, query.ByMin), k.ReservedMin},
			{measure(agent.MeasureReserved, query.ByMax), k.ReservedMax},
			{measure(agent.MeasureUsed, query.BySum), k.UsedSum}, {measure(agent.MeasureUsed, query.ByMin), k.UsedMin},
			{measure(agent.MeasureUsed, query.ByMax), k.UsedMax},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(agentapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[agent.ResourceAggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}

func aggregateDecimal(v query.DecimalValue) gen.AggregateDecimal {
	text := func(d *query.Decimal) *string {
		if d == nil {
			return nil
		}
		s := string(*d)
		return &s
	}
	return gen.AggregateDecimal{Count: v.Count, Sum: text(v.Sum), Min: text(v.Min), Max: text(v.Max)}
}

func values(v query.AggregateValues) gen.AgentResourceAggregateValues {
	out := gen.AgentResourceAggregateValues{Count: v.Count}
	if len(v.Decimals) > int(agent.MeasureUsed) {
		out.Capacity, out.Prereserved = aggregateDecimal(v.Decimals[agent.MeasureCapacity]), aggregateDecimal(v.Decimals[agent.MeasurePrereserved])
		out.Reserved, out.Used = aggregateDecimal(v.Decimals[agent.MeasureReserved]), aggregateDecimal(v.Decimals[agent.MeasureUsed])
	}
	return out
}

func aggregateResult(groups []query.Group[agent.ResourceGroupField], res query.AggregateResult) gen.AgentResourceAggregate {
	out := gen.AgentResourceAggregate{Total: values(res.Total), Groups: make([]gen.AgentResourceAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		var key gen.AgentResourceGroupKey
		for i, f := range groups {
			k := g.Keys[i]
			switch f.Field {
			case agent.ResourceGroupSlotName:
				if k.Text == nil {
					key.SlotName = patch.Null[string]()
				} else {
					key.SlotName = patch.Set(*k.Text)
				}
			case agent.ResourceGroupAgent:
				key.AgentId = uuidKey(k.UUID)
			case agent.ResourceGroupResourceGroup:
				key.ResourceGroupId = uuidKey(k.UUID)
			}
		}
		v := values(g.Values)
		out.Groups = append(out.Groups, gen.AgentResourceAggregateGroup{
			Key: key, Count: g.Values.Count, Capacity: v.Capacity, Prereserved: v.Prereserved, Reserved: v.Reserved, Used: v.Used,
		})
	}
	return out
}

func uuidKey(id *openapi_types.UUID) patch.Value[string] {
	if id == nil {
		return patch.Null[string]()
	}
	return patch.Set(id.String())
}
