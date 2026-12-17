package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/agentapi"
	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/resourceallocationapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
)

const resourceAllocationTypeName = "ResourceAllocation"

// resourceAllocationResolvers is the part of the Resolver the ResourceAllocation resolvers read:
// the Ops of the resource allocation reads. A resource allocation is read through its kernel,
// so it has no node loader.
type resourceAllocationResolvers struct {
	ResourceAllocations resourceallocationapi.Ops
}

// UseResourceAllocations sets the Ops of the resource allocation reads.
func (r *Resolver) UseResourceAllocations(ops resourceallocationapi.Ops) { r.ResourceAllocations = ops }

func (*resourceAllocationResolvers) addNodeLoaders(*Resolver, []dataloadgen.Option, map[string]*nodeLoader) {
}

func decimalOf(s string) scalar.Decimal { return scalar.Decimal(s) }

func resourceAllocationNode(a resourceallocation.Allocation) *gen.ResourceAllocation {
	out := &gen.ResourceAllocation{
		ID: compat.EncodeRelayID(resourceAllocationTypeName, a.ID.UUID()), FieldID: a.ID.UUID(), KernelID: a.KernelID.UUID(),
		SlotName: a.SlotName, Requested: decimalOf(a.Requested), Prereserved: decimalOf(a.Prereserved), Reserved: decimalOf(a.Reserved),
		PrereservedAt: a.PrereservedAt, ReservedAt: a.ReservedAt, UsedAt: a.UsedAt, FreedAt: a.FreedAt, CreatedAt: a.CreatedAt,
	}
	if a.Used != nil {
		out.Used = new(decimalOf(*a.Used))
	}
	return out
}

func resourceAllocationPage(res query.Result[resourceallocation.Allocation]) *gen.ResourceAllocationPage {
	out := &gen.ResourceAllocationPage{Items: make([]*gen.ResourceAllocation, 0, len(res.Items)), TotalCount: res.Total}
	for _, a := range res.Items {
		out.Items = append(out.Items, resourceAllocationNode(a))
	}
	return out
}

func resourceAllocationSearchInput(ctx context.Context, orderBy []*gen.ResourceAllocationOrderBy, limit, offset *int) (resourceallocation.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return resourceallocation.SearchInput{}, err
	}
	in := resourceallocation.SearchInput{Page: page, Skip: pageSkip(ctx)}
	for _, o := range orderBy {
		for _, e := range []struct {
			d *gen.OrderDirection
			f resourceallocation.OrderField
		}{
			{o.CreatedAt, resourceallocation.OrderCreatedAt}, {o.SlotName, resourceallocation.OrderSlotName},
			{o.Requested, resourceallocation.OrderRequested}, {o.Used, resourceallocation.OrderUsed},
		} {
			if e.d != nil {
				in.Order = append(in.Order, query.Order[resourceallocation.OrderField]{Field: e.f, Direction: orderDirection(*e.d)})
			}
		}
	}
	return in, nil
}

// resourceAllocationFields are the fields the filters of the resource allocation share.
type resourceAllocationFields struct {
	FieldID         *gen.UUIDFilter
	KernelID        *gen.UUIDFilter
	ResourceGroupID *gen.UUIDFilter
	SlotName        *gen.StringFilter
	Requested       *gen.DecimalFilter
	Used            *gen.DecimalFilter
	FreedAt         *gen.DateTimeFilter
}

func resourceAllocationBaseFilter(f resourceAllocationFields) resourceallocation.Filter {
	return resourceallocation.Filter{
		ID: uuidFilter(f.FieldID), KernelID: uuidFilter(f.KernelID), ResourceGroupID: uuidFilter(f.ResourceGroupID),
		SlotName: stringFilter(f.SlotName), Requested: decimalFilter(f.Requested), Used: decimalFilter(f.Used), FreedAt: timeFilter(f.FreedAt),
	}
}

func resourceAllocationFilter(f gen.ResourceAllocationFilter) resourceallocation.Filter {
	return resourceAllocationBaseFilter(resourceAllocationFields{
		FieldID: f.FieldID, KernelID: f.KernelID, ResourceGroupID: f.ResourceGroupID, SlotName: f.SlotName,
		Requested: f.Requested, Used: f.Used, FreedAt: f.FreedAt,
	})
}

func resourceAllocationAdminFilter(f gen.AdminResourceAllocationFilter) resourceallocation.Filter {
	out := resourceAllocationBaseFilter(resourceAllocationFields{
		FieldID: f.FieldID, KernelID: f.KernelID, ResourceGroupID: f.ResourceGroupID, SlotName: f.SlotName,
		Requested: f.Requested, Used: f.Used, FreedAt: f.FreedAt,
	})
	out.And, out.Or, out.Not = nestedResourceAllocationFilters(f.And, resourceAllocationAdminFilter),
		nestedResourceAllocationFilters(f.Or, resourceAllocationAdminFilter), nestedResourceAllocationFilters(f.Not, resourceAllocationAdminFilter)
	return out
}

func resourceAllocationScopedFilter(f gen.ScopedResourceAllocationFilter) resourceallocation.Filter {
	out := resourceAllocationBaseFilter(resourceAllocationFields{
		FieldID: f.FieldID, KernelID: f.KernelID, ResourceGroupID: f.ResourceGroupID, SlotName: f.SlotName,
		Requested: f.Requested, Used: f.Used, FreedAt: f.FreedAt,
	})
	out.And, out.Or, out.Not = nestedResourceAllocationFilters(f.And, resourceAllocationScopedFilter),
		nestedResourceAllocationFilters(f.Or, resourceAllocationScopedFilter), nestedResourceAllocationFilters(f.Not, resourceAllocationScopedFilter)
	return out
}

func nestedResourceAllocationFilters[T any](list []*T, conv func(T) resourceallocation.Filter) []resourceallocation.Filter {
	if list == nil {
		return nil
	}
	out := make([]resourceallocation.Filter, len(list))
	for i, f := range list {
		out[i] = conv(*f)
	}
	return out
}

func resourceAllocationGroups(g *gen.ResourceAllocationGroupBy) []query.Group[resourceallocation.GroupField] {
	if g == nil || g.SlotName == nil {
		return nil
	}
	return []query.Group[resourceallocation.GroupField]{{Field: resourceallocation.GroupSlotName}}
}

func resourceAllocationAggregateOrders(keys []*gen.ResourceAllocationAggregateOrderBy) []query.Order[resourceallocation.AggregatePart] {
	group := func(f resourceallocation.GroupField) resourceallocation.AggregatePart {
		return resourceallocation.AggregatePart{Group: &f}
	}
	measure := func(m resourceallocation.Measure, by query.AggregateBy) resourceallocation.AggregatePart {
		return resourceallocation.AggregatePart{Measure: &m, By: by}
	}
	if keys == nil {
		return nil
	}
	out := make([]query.Order[resourceallocation.AggregatePart], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			part resourceallocation.AggregatePart
			dir  *gen.OrderDirection
		}{
			{group(resourceallocation.GroupSlotName), k.SlotName}, {resourceallocation.AggregatePart{Count: true}, k.Count},
			{measure(resourceallocation.MeasureRequested, query.BySum), k.RequestedSum},
			{measure(resourceallocation.MeasureRequested, query.ByMin), k.RequestedMin},
			{measure(resourceallocation.MeasureRequested, query.ByMax), k.RequestedMax},
			{measure(resourceallocation.MeasureReserved, query.BySum), k.ReservedSum},
			{measure(resourceallocation.MeasureReserved, query.ByMin), k.ReservedMin},
			{measure(resourceallocation.MeasureReserved, query.ByMax), k.ReservedMax},
			{measure(resourceallocation.MeasureUsed, query.BySum), k.UsedSum},
			{measure(resourceallocation.MeasureUsed, query.ByMin), k.UsedMin},
			{measure(resourceallocation.MeasureUsed, query.ByMax), k.UsedMax},
		} {
			if e.dir != nil {
				out = append(out, query.Order[resourceallocation.AggregatePart]{Field: e.part, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

func resourceAllocationValues(v query.AggregateValues) *gen.ResourceAllocationAggregateValues {
	out := &gen.ResourceAllocationAggregateValues{Count: v.Count}
	if len(v.Decimals) > int(resourceallocation.MeasureUsed) {
		out.Requested = aggregateDecimal(v.Decimals[resourceallocation.MeasureRequested])
		out.Reserved = aggregateDecimal(v.Decimals[resourceallocation.MeasureReserved])
		out.Used = aggregateDecimal(v.Decimals[resourceallocation.MeasureUsed])
	}
	return out
}

func resourceAllocationGroupsOut(groups []query.Group[resourceallocation.GroupField], res query.AggregateResult) []*gen.ResourceAllocationAggregateGroup {
	out := make([]*gen.ResourceAllocationAggregateGroup, 0, len(res.Groups))
	for _, g := range res.Groups {
		key := &gen.ResourceAllocationGroupKey{}
		for i, f := range groups {
			if f.Field == resourceallocation.GroupSlotName {
				key.SlotName = g.Keys[i].Text
			}
		}
		v := resourceAllocationValues(g.Values)
		out = append(out, &gen.ResourceAllocationAggregateGroup{Key: key, Count: g.Values.Count, Requested: v.Requested, Reserved: v.Reserved, Used: v.Used})
	}
	return out
}

func resourceAllocationAggregate(groups []query.Group[resourceallocation.GroupField], res query.AggregateResult) *gen.ResourceAllocationAggregate {
	return &gen.ResourceAllocationAggregate{Total: resourceAllocationValues(res.Total), Groups: resourceAllocationGroupsOut(groups, res)}
}

func resourceAllocationScope(sc gen.ResourceAllocationAggregateScope) resourceallocation.AggregateScope {
	var out resourceallocation.AggregateScope
	switch {
	case sc.SessionID != nil:
		out.Session = new(sessionID(*sc.SessionID))
	case sc.UserID != nil:
		out.User = new(userID(*sc.UserID))
	case sc.ProjectID != nil:
		out.Project = new(projectID(*sc.ProjectID))
	case sc.DomainID != nil:
		out.Domain = new(domainID(*sc.DomainID))
	}
	return out
}

func resourceAllocationScopeRef(sc resourceallocation.AggregateScope) *gen.ResourceAllocationScopeRef {
	switch {
	case sc.Session != nil:
		return &gen.ResourceAllocationScopeRef{Type: "session", ID: sc.Session.UUID()}
	case sc.User != nil:
		return &gen.ResourceAllocationScopeRef{Type: "user", ID: sc.User.UUID()}
	case sc.Project != nil:
		return &gen.ResourceAllocationScopeRef{Type: "project", ID: sc.Project.UUID()}
	default:
		return &gen.ResourceAllocationScopeRef{Type: "domain", ID: sc.Domain.UUID()}
	}
}

// scopedResourceAllocationAggregates answers one entry for each scope: the values, or the
// reason the scope could not be answered.
func scopedResourceAllocationAggregates(groups []query.Group[resourceallocation.GroupField], list []resourceallocation.ScopedAggregate) []*gen.ScopedResourceAllocationAggregate {
	out := make([]*gen.ScopedResourceAllocationAggregate, len(list))
	for i, e := range list {
		entry := &gen.ScopedResourceAllocationAggregate{Scope: resourceAllocationScopeRef(e.Scope), Groups: []*gen.ResourceAllocationAggregateGroup{}}
		if e.Err != nil {
			msg := agentapi.FailureMessage(e.Err)
			entry.Error = &msg
		} else {
			entry.Total = resourceAllocationValues(e.Result.Total)
			entry.Groups = resourceAllocationGroupsOut(groups, e.Result)
		}
		out[i] = entry
	}
	return out
}

func limitsOut(l resourceallocation.EffectiveLimits) *gen.EffectiveResourceLimits {
	out := &gen.EffectiveResourceLimits{
		Assignable: limitListOut(l.Assignable),
		Breakdown:  &gen.EffectiveResourceLimitsBreakdown{User: scopeUsageOut(l.User), Domain: scopeUsageOut(l.Domain)},
	}
	if l.Project != nil {
		out.Breakdown.Project = scopeUsageOut(*l.Project)
	}
	if g := l.ResourceGroup; g != nil {
		out.Breakdown.ResourceGroup = &gen.ResourceGroupUsage{
			Capacity: slotQuantitiesOut(g.Capacity), Used: slotQuantitiesOut(g.Used), Free: slotQuantitiesOut(g.Free), MaxPerNode: slotQuantitiesOut(g.MaxPerNode),
		}
	}
	return out
}

func scopeUsageOut(u resourceallocation.ScopeUsage) *gen.ScopeResourceUsage {
	return &gen.ScopeResourceUsage{Limits: limitListOut(u.Limits), Used: slotQuantitiesOut(u.Used), Assignable: limitListOut(u.Assignable)}
}

func limitListOut(in []resourceallocation.Limit) []*gen.ResourceLimit {
	out := make([]*gen.ResourceLimit, len(in))
	for i, l := range in {
		out[i] = &gen.ResourceLimit{SlotName: l.SlotName}
		if l.Quantity != nil {
			out[i].Quantity = new(decimalOf(*l.Quantity))
		}
	}
	return out
}

func slotQuantitiesOut(in []resourceallocation.SlotQuantity) []*gen.ResourceSlotQuantity {
	out := make([]*gen.ResourceSlotQuantity, len(in))
	for i, q := range in {
		out[i] = &gen.ResourceSlotQuantity{SlotName: q.SlotName, Quantity: decimalOf(q.Quantity)}
	}
	return out
}

func kernelEntityID(id uuid.UUID) entity.KernelID { return entity.NewFieldID[entity.KernelKind](id) }
