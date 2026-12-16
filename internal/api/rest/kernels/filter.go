package kernelsrest

import (
	"github.com/lablup/backend.ai/internal/api/kernelapi"
	"github.com/lablup/backend.ai/internal/api/rest/kernels/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func adminFilter(f gen.AdminKernelFilter) (kernel.Filter, error) {
	out, err := fields(kernelFields{
		ID: f.Id, SessionID: f.SessionId, KernelGroupID: f.KernelGroupId, AgentID: f.AgentId,
		State: f.State, Result: f.Result, CreatedAt: f.CreatedAt, StartedAt: f.StartedAt, TerminatedAt: f.TerminatedAt,
	})
	if err != nil {
		return out, err
	}
	if out.And, err = nested(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nested(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nested(f.NOT)
	return out, err
}

func nested(list *[]gen.AdminKernelFilter) ([]kernel.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]kernel.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// kernelFields are the fields the filters of the kernel search share.
type kernelFields struct {
	ID, SessionID, KernelGroupID, AgentID *gen.UUIDFilter
	State                                 *gen.KernelStateEnumFilter
	Result                                *gen.SessionResultEnumFilter
	CreatedAt, StartedAt, TerminatedAt    *gen.DateTimeFilter
}

func fields(f kernelFields) (kernel.Filter, error) {
	out := kernel.Filter{
		ID: uuidFilter(f.ID), SessionID: uuidFilter(f.SessionID), KernelGroupID: uuidFilter(f.KernelGroupID), AgentID: uuidFilter(f.AgentID),
		CreatedAt: timeFilter(f.CreatedAt), StartedAt: timeFilter(f.StartedAt), TerminatedAt: timeFilter(f.TerminatedAt),
	}
	var err error
	if f.State != nil {
		if out.State, err = restfilter.EnumFilter[gen.KernelState, string](kernelapi.InvalidFilter, (*restfilter.EnumInput[gen.KernelState])(f.State)); err != nil {
			return out, err
		}
	}
	if f.Result != nil {
		out.Result, err = restfilter.EnumFilter[gen.SessionResult, string](kernelapi.InvalidFilter, (*restfilter.EnumInput[gen.SessionResult])(f.Result))
	}
	return out, err
}

func uuidFilter(f *gen.UUIDFilter) *query.UUIDFilter {
	return restfilter.UUID((*restfilter.UUIDInput)(f))
}

func timeFilter(f *gen.DateTimeFilter) *query.TimeFilter {
	return restfilter.DateTime((*restfilter.DateTimeInput)(f))
}

func orders(keys []gen.KernelOrderBy) ([]query.Order[kernel.OrderField], error) {
	var out []query.Order[kernel.OrderField]
	for _, k := range keys {
		for _, e := range []struct {
			d *gen.OrderDirection
			f kernel.OrderField
		}{
			{k.CreatedAt, kernel.OrderCreatedAt}, {k.TerminatedAt, kernel.OrderTerminatedAt},
			{k.StateChangedAt, kernel.OrderStateChangedAt}, {k.ClusterIdx, kernel.OrderClusterIdx},
		} {
			if e.d == nil {
				continue
			}
			d, err := restfilter.Direction(kernelapi.InvalidFilter, *e.d)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[kernel.OrderField]{Field: e.f, Direction: d})
		}
	}
	return out, nil
}
