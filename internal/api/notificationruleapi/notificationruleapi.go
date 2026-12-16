// Package notificationruleapi holds what the REST handler and the GraphQL resolvers of the
// notification rule share: the operations they call and the errors of a request that breaks a
// rule the schema cannot state.
package notificationruleapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Ops are the operations of the notification rule the API calls. The store methods document
// the permission and the failures of each.
type Ops interface {
	capability.Creator[notificationrule.CreateInput, notificationrule.Rule]
	capability.Getter[entity.NotificationRuleID, notificationrule.Rule]
	capability.Updater[entity.NotificationRuleID, notificationrule.UpdateInput, notificationrule.UpdateItem, notificationrule.Rule]
	capability.Purger[entity.NotificationRuleID, notificationrule.Rule]
	capability.GlobalOffsetSearcher[notificationrule.SearchInput, notificationrule.Rule]
	// SearchInChannel reads one page of the rules of a channel.
	SearchInChannel(ctx context.Context, channel entity.NotificationChannelID, in notificationrule.SearchInput) (query.Result[notificationrule.Rule], error)
	// Deliveries reads one page of the deliveries of a rule, the newest first.
	Deliveries(ctx context.Context, rule entity.NotificationRuleID, in notificationrule.DeliveryInput) (query.Result[notificationrule.Delivery], error)
	// Types lists the rule types.
	Types(ctx context.Context) ([]notificationrule.TypeInfo, error)
}

// UnsupportedChannelFilter is the message of a rule filter that sets the channel condition.
const UnsupportedChannelFilter = "the channel condition of a rule filter is not supported: filter on channelId"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(notificationrule.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(notificationrule.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// NotImplemented is the error of an operation the server does not offer yet.
func NotImplemented(op errcode.Operation, msg string) error {
	return errcode.NewEntity(notificationrule.Type(), op, errcode.NotImplemented).WithMsg(msg)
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
