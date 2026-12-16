// Package resourceallocationapi holds the resource allocation reads that the REST handlers and
// the GraphQL resolvers call: the searches, the aggregates, the effective resource limits and
// the availability of the resource presets.
package resourceallocationapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceallocation"
)

// Ops are the resource allocation reads. The store methods document the gates and the failures.
type Ops interface {
	// Search reads one page of every resource allocation under the global READ of the sessions.
	Search(ctx context.Context, in resourceallocation.SearchInput) (query.Result[resourceallocation.Allocation], error)
	// ScopedSearch reads one page of the resource allocations of sessions.
	ScopedSearch(ctx context.Context, in resourceallocation.ScopedSearchInput) (query.Result[resourceallocation.Allocation], error)
	// SearchOfSession reads one page of the resource allocations of the current kernels of a session.
	SearchOfSession(ctx context.Context, id entity.SessionID, in resourceallocation.SearchInput) (query.Result[resourceallocation.Allocation], error)
	// SearchOfKernel reads one page of the resource allocations of a kernel.
	SearchOfKernel(ctx context.Context, id entity.KernelID, in resourceallocation.SearchInput) (query.Result[resourceallocation.Allocation], error)
	// Aggregate sums the quantities of every resource allocation.
	Aggregate(ctx context.Context, in resourceallocation.AggregateInput) (query.AggregateResult, error)
	// ScopedAggregates answers the aggregate for each scope, in request order.
	ScopedAggregates(ctx context.Context, in resourceallocation.ScopedAggregateInput) ([]resourceallocation.ScopedAggregate, error)
	// EffectiveLimits computes what the acting user can assign in a project and a resource group.
	EffectiveLimits(ctx context.Context, in resourceallocation.LimitsInput) (resourceallocation.EffectiveLimits, error)
	// AdminEffectiveLimits computes what any user can assign. Only a superadmin may run it.
	AdminEffectiveLimits(ctx context.Context, in resourceallocation.LimitsInput) (resourceallocation.EffectiveLimits, error)
	// PresetAvailabilities lists the resource presets and whether the acting user can run each.
	PresetAvailabilities(ctx context.Context, in resourceallocation.LimitsInput) ([]resourceallocation.PresetAvailability, error)
}

// InvalidFilter is the error of a filter or an order the resource allocation search does not take.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(resourceallocation.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
