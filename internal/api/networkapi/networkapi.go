// Package networkapi is what the REST and GraphQL sides of the network share: the operations
// they call and the errors of a request the schema cannot state.
package networkapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/network"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the network the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	Create(ctx context.Context, in network.CreateInput) (network.Network, error)
	Get(ctx context.Context, id entity.NetworkID) (network.Network, error)
	BulkGet(ctx context.Context, ids []entity.NetworkID) (query.Partial[entity.NetworkID, network.Network], error)
	Update(ctx context.Context, id entity.NetworkID, in network.UpdateInput) (network.Network, error)
	Purge(ctx context.Context, id entity.NetworkID) (network.Network, error)
	PartialBulkPurge(ctx context.Context, ids []entity.NetworkID) (query.Partial[entity.NetworkID, network.Network], error)
	GlobalSearch(ctx context.Context, in network.SearchInput) (query.Result[network.Network], error)
	ScopedSearch(ctx context.Context, scopes []network.Scope, in network.SearchInput) (query.Result[network.Network], error)
	capability.ParentLister[network.Scope, network.SearchInput, network.Network]
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(network.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// Scopes turns the id lists of a scope into the scopes of a search. At least one id is
// needed.
func Scopes(domains, projects []entity.RuntimeID) ([]network.Scope, error) {
	out := make([]network.Scope, 0, len(domains)+len(projects))
	for _, id := range domains {
		out = append(out, network.Scope{Kind: network.ScopeDomain, ID: id})
	}
	for _, id := range projects {
		out = append(out, network.Scope{Kind: network.ScopeProject, ID: id})
	}
	if len(out) == 0 {
		return nil, errcode.NewEntity(network.Type(), errcode.Search, errcode.InvalidInput).WithMsg("the scope names no id")
	}
	return out, nil
}
