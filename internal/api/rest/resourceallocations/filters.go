package resourceallocationsrest

import (
	"github.com/lablup/backend.ai/internal/api/resourceallocationapi"
	"github.com/lablup/backend.ai/internal/api/rest/resourceallocations/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
)

// baseFilter converts the fields the filters of the resource allocation share.
func baseFilter(f gen.ResourceAllocationFilter) resourceallocation.Filter {
	return resourceallocation.Filter{
		ID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), KernelID: restfilter.UUID((*restfilter.UUIDInput)(f.KernelId)),
		ResourceGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.ResourceGroupId)),
		SlotName:        restfilter.String((*restfilter.StringInput)(f.SlotName)),
		Requested:       restfilter.Decimal((*restfilter.DecimalInput)(f.Requested)), Used: restfilter.Decimal((*restfilter.DecimalInput)(f.Used)),
		FreedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.FreedAt)),
	}
}

func adminFilter(f gen.AdminResourceAllocationFilter) resourceallocation.Filter {
	out := baseFilter(gen.ResourceAllocationFilter{
		FreedAt: f.FreedAt, Id: f.Id, KernelId: f.KernelId, Requested: f.Requested,
		ResourceGroupId: f.ResourceGroupId, SlotName: f.SlotName, Used: f.Used,
	})
	out.And, out.Or, out.Not = nested(f.AND, adminFilter), nested(f.OR, adminFilter), nested(f.NOT, adminFilter)
	return out
}

func scopedFilter(f gen.ScopedResourceAllocationFilter) resourceallocation.Filter {
	out := baseFilter(gen.ResourceAllocationFilter{
		FreedAt: f.FreedAt, Id: f.Id, KernelId: f.KernelId, Requested: f.Requested,
		ResourceGroupId: f.ResourceGroupId, SlotName: f.SlotName, Used: f.Used,
	})
	out.And, out.Or, out.Not = nested(f.AND, scopedFilter), nested(f.OR, scopedFilter), nested(f.NOT, scopedFilter)
	return out
}

func nested[T any](list *[]T, conv func(T) resourceallocation.Filter) []resourceallocation.Filter {
	if list == nil {
		return nil
	}
	out := make([]resourceallocation.Filter, len(*list))
	for i, f := range *list {
		out[i] = conv(f)
	}
	return out
}

func searchInput(limit, offset *int, orderBy *[]gen.ResourceAllocationOrderBy) (resourceallocation.SearchInput, error) {
	page, err := pageArgs(limit, offset)
	if err != nil {
		return resourceallocation.SearchInput{}, err
	}
	in := resourceallocation.SearchInput{Page: page}
	if orderBy == nil {
		return in, nil
	}
	for _, k := range *orderBy {
		for _, e := range []struct {
			field resourceallocation.OrderField
			dir   *gen.OrderDirection
		}{
			{resourceallocation.OrderCreatedAt, k.CreatedAt}, {resourceallocation.OrderSlotName, k.SlotName},
			{resourceallocation.OrderRequested, k.Requested}, {resourceallocation.OrderUsed, k.Used},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(resourceallocationapi.InvalidFilter, *e.dir)
			if err != nil {
				return in, err
			}
			in.Order = append(in.Order, query.Order[resourceallocation.OrderField]{Field: e.field, Direction: d})
		}
	}
	return in, nil
}

func groupsIn(g *gen.ResourceAllocationGroupBy) []query.Group[resourceallocation.GroupField] {
	if g == nil || g.SlotName == nil {
		return nil
	}
	return []query.Group[resourceallocation.GroupField]{{Field: resourceallocation.GroupSlotName}}
}

func aggregateOrders(keys []gen.ResourceAllocationAggregateOrderBy) ([]query.Order[resourceallocation.AggregatePart], error) {
	group := func(f resourceallocation.GroupField) resourceallocation.AggregatePart {
		return resourceallocation.AggregatePart{Group: &f}
	}
	measure := func(m resourceallocation.Measure, by query.AggregateBy) resourceallocation.AggregatePart {
		return resourceallocation.AggregatePart{Measure: &m, By: by}
	}
	var out []query.Order[resourceallocation.AggregatePart]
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
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(resourceallocationapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[resourceallocation.AggregatePart]{Field: e.part, Direction: d})
		}
	}
	return out, nil
}
