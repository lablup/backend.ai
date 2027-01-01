// Package chatconnectionapi holds the operations of the chat connections the REST handler and
// the GraphQL resolver call.
package chatconnectionapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the chat connections the API calls. Each reaches the connections of
// the acting user only; the store methods document the permission and the failures of each.
type Ops interface {
	// Create saves a connection of the acting user.
	Create(ctx context.Context, in chatconnection.CreateInput) (chatconnection.ChatConnection, error)
	// Get reads a connection.
	Get(ctx context.Context, id entity.ChatConnectionID) (chatconnection.ChatConnection, error)
	// MySearch reads one page of the connections of the acting user.
	MySearch(ctx context.Context, in chatconnection.SearchInput) (query.Result[chatconnection.ChatConnection], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(chatconnection.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
