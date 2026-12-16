package agentsrest

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/kernelapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/agents/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// SearchKernelsOfAgent reads one page of the kernels that run on an agent, under the READ of the
// sessions in the scope of the agent. A search with no condition on the state returns the
// current kernels.
func (h *Handler) SearchKernelsOfAgent(ctx context.Context, req gen.SearchKernelsOfAgentRequestObject) (gen.SearchKernelsOfAgentResponseObject, error) {
	var in kernel.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = kernelFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = kernelOrders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.kernels.SearchOfAgent(ctx, []entity.AgentID{agentID(req.AgentId)}, in)
	if err != nil {
		return nil, err
	}
	out := gen.KernelPage{Items: make([]gen.Kernel, 0, len(res.Items)), TotalCount: res.Total}
	for _, k := range res.Items {
		out.Items = append(out.Items, kernelResponse(k))
	}
	return gen.SearchKernelsOfAgent200JSONResponse(out), nil
}

func kernelFilter(f gen.KernelFilter) (kernel.Filter, error) {
	out := kernel.Filter{
		ID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), SessionID: restfilter.UUID((*restfilter.UUIDInput)(f.SessionId)),
		KernelGroupID: restfilter.UUID((*restfilter.UUIDInput)(f.KernelGroupId)), AgentID: restfilter.UUID((*restfilter.UUIDInput)(f.AgentId)),
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), StartedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.StartedAt)),
		TerminatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.TerminatedAt)),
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

func kernelOrders(keys []gen.KernelOrderBy) ([]query.Order[kernel.OrderField], error) {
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

func kernelResponse(k session.Kernel) gen.Kernel {
	out := gen.Kernel{
		Id: k.ID.UUID(), SessionId: k.SessionID.UUID(), KernelGroupId: k.KernelGroupID.UUID(), ClusterRole: k.ClusterRole,
		ClusterIdx: int(k.ClusterIdx), LocalRank: int(k.LocalRank), ClusterHostname: k.ClusterHostname,
		State: gen.KernelState(k.State), StateChangedAt: k.StateChangedAt, Result: gen.SessionResult(k.Result),
		StartedAt: k.StartedAt, TerminatedAt: k.TerminatedAt, CreatedAt: k.CreatedAt, UpdatedAt: k.UpdatedAt,
	}
	if k.AgentID != nil {
		id := k.AgentID.UUID()
		out.AgentId = &id
	}
	if k.ExitCode != nil {
		c := int(*k.ExitCode)
		out.ExitCode = &c
	}
	return out
}
