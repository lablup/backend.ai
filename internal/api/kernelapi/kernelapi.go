// Package kernelapi holds the kernel searches that the REST handlers and the GraphQL resolvers
// call. The get of a kernel and the kernels under a session are served by sessionapi.
package kernelapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/kernel"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Ops are the kernel searches. The store methods document the gates and the failures.
type Ops interface {
	// Search reads one page of every kernel under the global READ of the sessions.
	Search(ctx context.Context, in kernel.SearchInput) (query.Result[session.Kernel], error)
	// SearchOfAgent reads one page of the kernels of agents.
	SearchOfAgent(ctx context.Context, agents []entity.AgentID, in kernel.SearchInput) (query.Result[session.Kernel], error)
}

// InvalidFilter is the error of a filter or an order the kernel search does not take.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(kernel.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
