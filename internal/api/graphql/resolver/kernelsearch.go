package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// kernelSearchInput reads the page, the order and the part of the answer the caller reads.
func kernelSearchInput(ctx context.Context, orderBy []*gen.KernelOrderBy, limit, offset *int) (kernel.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return kernel.SearchInput{}, err
	}
	in := kernel.SearchInput{Page: page, Skip: pageSkip(ctx)}
	if orderBy != nil {
		in.Order = make([]query.Order[kernel.OrderField], 0, len(orderBy))
		for _, o := range orderBy {
			for _, e := range []struct {
				d *gen.OrderDirection
				f kernel.OrderField
			}{
				{o.CreatedAt, kernel.OrderCreatedAt}, {o.TerminatedAt, kernel.OrderTerminatedAt},
				{o.StateChangedAt, kernel.OrderStateChangedAt}, {o.ClusterIdx, kernel.OrderClusterIdx},
			} {
				if e.d != nil {
					in.Order = append(in.Order, query.Order[kernel.OrderField]{Field: e.f, Direction: orderDirection(*e.d)})
				}
			}
		}
	}
	return in, nil
}

// kernelFields are the fields the filters of the kernel search share.
type kernelFields struct {
	FieldID, SessionID, KernelGroupID, AgentID *gen.UUIDFilter
	State                                      *gen.KernelStateEnumFilter
	Result                                     *gen.SessionResultEnumFilter
	CreatedAt, StartedAt, TerminatedAt         *gen.DateTimeFilter
}

func kernelFilterOf(f kernelFields) kernel.Filter {
	out := kernel.Filter{
		ID: uuidFilter(f.FieldID), SessionID: uuidFilter(f.SessionID), KernelGroupID: uuidFilter(f.KernelGroupID), AgentID: uuidFilter(f.AgentID),
		CreatedAt: timeFilter(f.CreatedAt), StartedAt: timeFilter(f.StartedAt), TerminatedAt: timeFilter(f.TerminatedAt),
	}
	if s := f.State; s != nil {
		out.State = enumFilter[gen.KernelState, string](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	if s := f.Result; s != nil {
		out.Result = enumFilter[gen.SessionResult, string](s.Equals, s.NotEquals, s.In, s.NotIn)
	}
	return out
}

func kernelAdminFilter(f gen.AdminKernelFilter) kernel.Filter {
	out := kernelFilterOf(kernelFields{
		FieldID: f.FieldID, SessionID: f.SessionID, KernelGroupID: f.KernelGroupID, AgentID: f.AgentID, State: f.State,
		Result: f.Result, CreatedAt: f.CreatedAt, StartedAt: f.StartedAt, TerminatedAt: f.TerminatedAt,
	})
	out.And, out.Or, out.Not = nestedKernelFilters(f.And), nestedKernelFilters(f.Or), nestedKernelFilters(f.Not)
	return out
}

func nestedKernelFilters(list []*gen.AdminKernelFilter) []kernel.Filter {
	if list == nil {
		return nil
	}
	out := make([]kernel.Filter, len(list))
	for i, f := range list {
		out[i] = kernelAdminFilter(*f)
	}
	return out
}

// kernelAgentID is the agent a kernel runs on, nil before it is placed. It reads the current
// kernels of the session through the loader and, for a kernel of an earlier run, the kernel itself.
func (r *Resolver) kernelAgentID(ctx context.Context, k *gen.Kernel) (*uuid.UUID, error) {
	kernels, err := r.kernelsOf(ctx, k.SessionID)
	if err != nil {
		return nil, err
	}
	id := entity.NewFieldID[entity.KernelKind](k.FieldID)
	for _, c := range kernels {
		if c.ID == id {
			return agentUUID(c.AgentID), nil
		}
	}
	ops, err := r.sessions()
	if err != nil {
		return nil, err
	}
	res, err := ops.BulkGetKernels(ctx, []entity.KernelID{id})
	if err != nil || len(res.Successes) == 0 {
		return nil, err
	}
	return agentUUID(res.Successes[0].AgentID), nil
}

func agentUUID(id *entity.AgentID) *uuid.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}
