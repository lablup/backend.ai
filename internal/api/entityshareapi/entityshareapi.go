// Package entityshareapi holds the operations of the entity share the REST handler and the
// GraphQL resolver call.
package entityshareapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityshare"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the entity share the API calls.
type Ops interface {
	// Get reads one share.
	Get(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error)
	// ScopedSearch reads one page of the shares of the scope of in.
	ScopedSearch(ctx context.Context, in entityshare.ScopedSearchInput) (query.Result[entityshare.EntityShare], error)
	// MySearch reads one page of the shares the acting user offered or received.
	MySearch(ctx context.Context, in entityshare.MySearchInput) (query.Result[entityshare.EntityShare], error)
	// Create offers a share.
	Create(ctx context.Context, in entityshare.CreateInput) (entityshare.EntityShare, error)
	// Accept accepts an offer.
	Accept(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error)
	// Reject rejects an offer.
	Reject(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error)
	// Leave gives an accepted share back.
	Leave(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error)
	// Cancel cancels a pending offer.
	Cancel(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error)
	// Revoke takes an accepted share back.
	Revoke(ctx context.Context, id entity.EntityShareID) (entityshare.EntityShare, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(entityshare.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
