package chatconnectionapi

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the chat connections the API calls. Each reaches the connections of
// the acting user only; the store methods document the permission and the failures of each.
type Ops interface {
	// Revealer returns the API key of a connection.
	Revealer
	// Create saves a connection of the acting user.
	Create(ctx context.Context, in chatconnection.CreateInput) (chatconnection.ChatConnection, error)
	// Update changes a connection of the acting user.
	Update(ctx context.Context, id chatconnection.ID, in chatconnection.UpdateInput) (chatconnection.ChatConnection, error)
	// Purge deletes a connection of the acting user and returns it as it was.
	Purge(ctx context.Context, id chatconnection.ID) (chatconnection.ChatConnection, error)
	// Getter reads connections by id.
	capability.Getter[chatconnection.ID, chatconnection.ChatConnection]
	// MySearch reads one page of the connections of the acting user.
	MySearch(ctx context.Context, in chatconnection.SearchInput) (query.Result[chatconnection.ChatConnection], error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(chatconnection.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}
