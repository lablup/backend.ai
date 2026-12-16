package resourceallocationsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourceallocationapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/resourceallocations/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops resourceallocationapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops resourceallocationapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

func pageArgs(limit, offset *int) (query.Page, error) {
	return pageinput.Args{Limit: limit, Offset: offset}.Page()
}

// AdminSearchResourceAllocations reads one page of every resource allocation.
func (h *Handler) AdminSearchResourceAllocations(ctx context.Context, req gen.AdminSearchResourceAllocationsRequestObject) (gen.AdminSearchResourceAllocationsResponseObject, error) {
	var in resourceallocation.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			in.Filter = adminFilter(*b.Filter)
		}
	}
	res, err := h.ops.Search(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchResourceAllocations200JSONResponse(page(res)), nil
}

// ScopedSearchResourceAllocations reads one page of the resource allocations of the sessions named.
func (h *Handler) ScopedSearchResourceAllocations(ctx context.Context, req gen.ScopedSearchResourceAllocationsRequestObject) (gen.ScopedSearchResourceAllocationsResponseObject, error) {
	b := req.Body
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		in.Filter = scopedFilter(*b.Filter)
	}
	sessions := make([]entity.SessionID, len(b.Scope.SessionIds))
	for i, id := range b.Scope.SessionIds {
		sessions[i] = entity.NewID[entity.SessionKind](id)
	}
	res, err := h.ops.ScopedSearch(ctx, resourceallocation.ScopedSearchInput{Sessions: sessions, SearchInput: in})
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchResourceAllocations200JSONResponse(page(res)), nil
}

// AdminAggregateResourceAllocations sums the quantities in total and for each group.
func (h *Handler) AdminAggregateResourceAllocations(ctx context.Context, req gen.AdminAggregateResourceAllocationsRequestObject) (gen.AdminAggregateResourceAllocationsResponseObject, error) {
	var in resourceallocation.AggregateInput
	if b := req.Body; b != nil {
		in.Limit = b.Limit
		if b.Filter != nil {
			in.Filter = adminFilter(*b.Filter)
		}
		in.GroupBy = groupsIn(b.GroupBy)
		if b.OrderBy != nil {
			var err error
			if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.Aggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateResourceAllocations200JSONResponse(aggregateResult(in.GroupBy, res)), nil
}

// ScopedAggregateResourceAllocations sums the quantities of each scope. A scope that cannot be
// answered has the reason in its entry, and the others are still answered.
func (h *Handler) ScopedAggregateResourceAllocations(ctx context.Context, req gen.ScopedAggregateResourceAllocationsRequestObject) (gen.ScopedAggregateResourceAllocationsResponseObject, error) {
	b := req.Body
	in := resourceallocation.ScopedAggregateInput{
		Scopes:         make([]resourceallocation.AggregateScope, len(b.Scope)),
		AggregateInput: resourceallocation.AggregateInput{Limit: b.Limit, GroupBy: groupsIn(b.GroupBy)},
	}
	for i, sc := range b.Scope {
		in.Scopes[i] = scopeOf(sc)
	}
	if b.Filter != nil {
		in.Filter = scopedFilter(*b.Filter)
	}
	if b.OrderBy != nil {
		var err error
		if in.Order, err = aggregateOrders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedAggregates(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ScopedResourceAllocationAggregateList{Items: make([]gen.ScopedResourceAllocationAggregate, len(res))}
	for i, e := range res {
		entry := gen.ScopedResourceAllocationAggregate{Scope: scopeRef(e.Scope), Groups: []gen.ResourceAllocationAggregateGroup{}}
		if e.Err != nil {
			msg := agentapi.FailureMessage(e.Err)
			entry.Error = &msg
		} else {
			agg := aggregateResult(in.GroupBy, e.Result)
			entry.Total, entry.Groups = &agg.Total, agg.Groups
		}
		out.Items[i] = entry
	}
	return gen.ScopedAggregateResourceAllocations200JSONResponse(out), nil
}

func scopeOf(sc gen.ResourceAllocationAggregateScope) resourceallocation.AggregateScope {
	var out resourceallocation.AggregateScope
	switch {
	case sc.SessionId != nil:
		out.Session = new(entity.NewID[entity.SessionKind](*sc.SessionId))
	case sc.UserId != nil:
		out.User = new(entity.NewID[entity.UserKind](*sc.UserId))
	case sc.ProjectId != nil:
		out.Project = new(entity.NewID[entity.ProjectKind](*sc.ProjectId))
	case sc.DomainId != nil:
		out.Domain = new(entity.NewID[entity.DomainKind](*sc.DomainId))
	}
	return out
}

func scopeRef(sc resourceallocation.AggregateScope) gen.ResourceAllocationScopeRef {
	switch {
	case sc.Session != nil:
		return gen.ResourceAllocationScopeRef{Type: "session", Id: sc.Session.UUID()}
	case sc.User != nil:
		return gen.ResourceAllocationScopeRef{Type: "user", Id: sc.User.UUID()}
	case sc.Project != nil:
		return gen.ResourceAllocationScopeRef{Type: "project", Id: sc.Project.UUID()}
	default:
		return gen.ResourceAllocationScopeRef{Type: "domain", Id: sc.Domain.UUID()}
	}
}

// EffectiveResourceLimits computes what the caller can assign in a project and a resource group.
func (h *Handler) EffectiveResourceLimits(ctx context.Context, req gen.EffectiveResourceLimitsRequestObject) (gen.EffectiveResourceLimitsResponseObject, error) {
	b := req.Body
	res, err := h.ops.EffectiveLimits(ctx, resourceallocation.LimitsInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId),
	})
	if err != nil {
		return nil, err
	}
	return gen.EffectiveResourceLimits200JSONResponse(limitsResponse(res)), nil
}

// AdminEffectiveResourceLimits computes what a user can assign in a project and a resource group.
func (h *Handler) AdminEffectiveResourceLimits(ctx context.Context, req gen.AdminEffectiveResourceLimitsRequestObject) (gen.AdminEffectiveResourceLimitsResponseObject, error) {
	b := req.Body
	res, err := h.ops.AdminEffectiveLimits(ctx, resourceallocation.LimitsInput{
		UserID:    new(entity.NewID[entity.UserKind](b.UserId)),
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId),
	})
	if err != nil {
		return nil, err
	}
	return gen.AdminEffectiveResourceLimits200JSONResponse(limitsResponse(res)), nil
}

// ResourcePresetAvailabilities lists the resource presets and whether the caller can run each.
func (h *Handler) ResourcePresetAvailabilities(ctx context.Context, req gen.ResourcePresetAvailabilitiesRequestObject) (gen.ResourcePresetAvailabilitiesResponseObject, error) {
	b := req.Body
	res, err := h.ops.PresetAvailabilities(ctx, resourceallocation.LimitsInput{
		ProjectID: entity.NewID[entity.ProjectKind](b.ProjectId), ResourceGroupID: entity.NewID[entity.ResourceGroupKind](b.ResourceGroupId),
	})
	if err != nil {
		return nil, err
	}
	out := gen.ResourcePresetAvailabilitiesPayload{Presets: make([]gen.ResourcePresetAvailability, len(res))}
	for i, p := range res {
		a := gen.ResourcePresetAvailability{
			Id: p.ID.UUID(), Name: p.Name, ResourceSlots: slotQuantities(p.ResourceSlots), SharedMemory: p.SharedMemory, Available: p.Available,
		}
		if p.ResourceGroupID != nil {
			a.ResourceGroupId = new(openapi_types.UUID(p.ResourceGroupID.UUID()))
		}
		out.Presets[i] = a
	}
	return gen.ResourcePresetAvailabilities200JSONResponse(out), nil
}

func limitsResponse(l resourceallocation.EffectiveLimits) gen.EffectiveResourceLimits {
	out := gen.EffectiveResourceLimits{
		Assignable: limitList(l.Assignable),
		Breakdown:  gen.EffectiveResourceLimitsBreakdown{User: scopeUsage(l.User), Domain: scopeUsage(l.Domain)},
	}
	if l.Project != nil {
		out.Breakdown.Project = new(scopeUsage(*l.Project))
	}
	if g := l.ResourceGroup; g != nil {
		out.Breakdown.ResourceGroup = &gen.ResourceGroupUsage{
			Capacity: slotQuantities(g.Capacity), Used: slotQuantities(g.Used), Free: slotQuantities(g.Free), MaxPerNode: slotQuantities(g.MaxPerNode),
		}
	}
	return out
}

func scopeUsage(u resourceallocation.ScopeUsage) gen.ScopeResourceUsage {
	return gen.ScopeResourceUsage{Limits: limitList(u.Limits), Used: slotQuantities(u.Used), Assignable: limitList(u.Assignable)}
}

func limitList(in []resourceallocation.Limit) []gen.ResourceLimit {
	out := make([]gen.ResourceLimit, len(in))
	for i, l := range in {
		out[i] = gen.ResourceLimit{SlotName: l.SlotName, Quantity: l.Quantity}
	}
	return out
}

func slotQuantities(in []resourceallocation.SlotQuantity) []gen.ResourceSlotQuantity {
	out := make([]gen.ResourceSlotQuantity, len(in))
	for i, q := range in {
		out[i] = gen.ResourceSlotQuantity{SlotName: q.SlotName, Quantity: q.Quantity}
	}
	return out
}

func allocationResponse(a resourceallocation.Allocation) gen.ResourceAllocation {
	return gen.ResourceAllocation{
		Id: a.ID.UUID(), KernelId: a.KernelID.UUID(), SlotName: a.SlotName, Requested: a.Requested, Prereserved: a.Prereserved,
		Reserved: a.Reserved, Used: a.Used, PrereservedAt: a.PrereservedAt, ReservedAt: a.ReservedAt, UsedAt: a.UsedAt,
		FreedAt: a.FreedAt, CreatedAt: a.CreatedAt,
	}
}

func page(res query.Result[resourceallocation.Allocation]) gen.ResourceAllocationPage {
	out := gen.ResourceAllocationPage{Items: make([]gen.ResourceAllocation, 0, len(res.Items)), TotalCount: res.Total}
	for _, a := range res.Items {
		out.Items = append(out.Items, allocationResponse(a))
	}
	return out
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

func values(v query.AggregateValues) gen.ResourceAllocationAggregateValues {
	out := gen.ResourceAllocationAggregateValues{Count: v.Count}
	if len(v.Decimals) > int(resourceallocation.MeasureUsed) {
		out.Requested = aggregateDecimal(v.Decimals[resourceallocation.MeasureRequested])
		out.Reserved = aggregateDecimal(v.Decimals[resourceallocation.MeasureReserved])
		out.Used = aggregateDecimal(v.Decimals[resourceallocation.MeasureUsed])
	}
	return out
}

func aggregateResult(groups []query.Group[resourceallocation.GroupField], res query.AggregateResult) gen.ResourceAllocationAggregate {
	out := gen.ResourceAllocationAggregate{Total: values(res.Total), Groups: make([]gen.ResourceAllocationAggregateGroup, 0, len(res.Groups))}
	for _, g := range res.Groups {
		var key gen.ResourceAllocationGroupKey
		for i, f := range groups {
			if f.Field != resourceallocation.GroupSlotName {
				continue
			}
			if k := g.Keys[i]; k.Text == nil {
				key.SlotName = patch.Null[string]()
			} else {
				key.SlotName = patch.Set(*k.Text)
			}
		}
		v := values(g.Values)
		out.Groups = append(out.Groups, gen.ResourceAllocationAggregateGroup{
			Key: key, Count: g.Values.Count, Requested: v.Requested, Reserved: v.Reserved, Used: v.Used,
		})
	}
	return out
}
