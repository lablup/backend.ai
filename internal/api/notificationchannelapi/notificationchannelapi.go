// Package notificationchannelapi holds what the REST handler and the GraphQL resolvers of the
// notification channel share: the operations they call and the errors of a request that breaks
// a rule the schema cannot state.
package notificationchannelapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
)

// Ops are the operations of the notification channel the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[notificationchannel.CreateInput, notificationchannel.Channel]
	capability.Getter[entity.NotificationChannelID, notificationchannel.Channel]
	capability.Updater[entity.NotificationChannelID, notificationchannel.UpdateInput, notificationchannel.UpdateItem, notificationchannel.Channel]
	capability.Purger[entity.NotificationChannelID, notificationchannel.Channel]
	capability.GlobalOffsetSearcher[notificationchannel.SearchInput, notificationchannel.Channel]
	// Types lists the entity extensions of the channel types.
	Types(ctx context.Context) ([]entityext.Description, error)
	// EnableType and DisableType switch an entity extension and return its description.
	EnableType(ctx context.Context, name entityext.Name) (entityext.Description, error)
	DisableType(ctx context.Context, name entityext.Name) (entityext.Description, error)
}

// Tester sends the test message of a channel. The notification service implements it.
type Tester interface {
	// TestChannel sends message through the channel and returns an error when it does not
	// accept it. The caller needs the update permission on the channel.
	TestChannel(ctx context.Context, id entity.NotificationChannelID, message string) error
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(notificationchannel.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(notificationchannel.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the message
// of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
