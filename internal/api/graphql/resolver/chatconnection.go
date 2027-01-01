package resolver

import (
	"context"

	"github.com/lablup/backend.ai/internal/api/chatconnectionapi"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/chatconnection"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// chatConnectionResolvers is the part of the Resolver the ChatConnection resolvers read.
type chatConnectionResolvers struct {
	// ChatConnections runs the operations of the chat connection. The slot of the entity sets it.
	ChatConnections chatconnectionapi.Ops
}

// UseChatConnections sets the Ops of the resolvers; the slot calls it in connect.
func (r *Resolver) UseChatConnections(ops chatconnectionapi.Ops) { r.ChatConnections = ops }

func chatConnectionNode(c chatconnection.ChatConnection) *gen.ChatConnection {
	return &gen.ChatConnection{
		FieldID: c.ID.UUID(), UserID: c.UserID.UUID(), Name: c.Name, BaseURL: c.BaseURL, HasAPIKey: c.HasAPIKey,
		Model: c.Model, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func chatConnectionOrders(keys []*gen.ChatConnectionOrderBy) []query.Order[chatconnection.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[chatconnection.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.Name != nil:
			out = append(out, query.Order[chatconnection.OrderField]{Field: chatconnection.OrderName, Direction: orderDirection(*k.Name)})
		case k.CreatedAt != nil:
			out = append(out, query.Order[chatconnection.OrderField]{Field: chatconnection.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.UpdatedAt != nil:
			out = append(out, query.Order[chatconnection.OrderField]{Field: chatconnection.OrderUpdatedAt, Direction: orderDirection(*k.UpdatedAt)})
		}
	}
	return out
}

func chatConnectionFilter(f gen.ScopedChatConnectionFilter) chatconnection.Filter {
	nest := func(list []*gen.ScopedChatConnectionFilter) []chatconnection.Filter {
		if len(list) == 0 {
			return nil
		}
		res := make([]chatconnection.Filter, len(list))
		for i, c := range list {
			res[i] = chatConnectionFilter(*c)
		}
		return res
	}
	return chatconnection.Filter{
		FieldID: uuidFilter(f.FieldID), Name: stringFilter(f.Name), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
		And: nest(f.And), Or: nest(f.Or), Not: nest(f.Not),
	}
}

func chatConnectionSearchInput(ctx context.Context, filter *gen.ScopedChatConnectionFilter, orderBy []*gen.ChatConnectionOrderBy, limit, offset *int) (chatconnection.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return chatconnection.SearchInput{}, err
	}
	in := chatconnection.SearchInput{Page: page, Order: chatConnectionOrders(orderBy), Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = chatConnectionFilter(*filter)
	}
	return in, nil
}
