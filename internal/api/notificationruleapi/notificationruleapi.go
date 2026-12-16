// Package notificationruleapi holds what the REST handler and the GraphQL resolvers of the
// notification rule share: the operations they call and the errors of a request that breaks a
// rule the schema cannot state.
package notificationruleapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"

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

// Tester sends the test message of a rule. The notification service implements it.
type Tester interface {
	// TestRule makes the message of the rule from data and sends it through the channel of the
	// rule. It returns the message. The caller needs the update permission on the rule and the
	// read permission on the channel.
	TestRule(ctx context.Context, id entity.NotificationRuleID, data map[string]string) (string, error)
}

// TestData returns the data of a test message from its JSON object, with each value as the
// text the worker gives a template: a string as it is, a number, a bool or null as its JSON
// text (`3`, `true`, an empty text for null), and an object or an array as compact JSON text.
func TestData(raw json.RawMessage) (map[string]string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, InvalidInput(errcode.Update, "data must be an object")
	}
	data := make(map[string]string, len(fields))
	for k, v := range fields {
		text, err := dataText(v)
		if err != nil {
			return nil, InvalidInput(errcode.Update, "data."+k+" is not valid JSON")
		}
		data[k] = text
	}
	return data, nil
}

func dataText(v json.RawMessage) (string, error) {
	var buf bytes.Buffer
	if err := json.Compact(&buf, v); err != nil {
		return "", err
	}
	text := buf.String()
	switch {
	case text == "null":
		return "", nil
	case strings.HasPrefix(text, `"`):
		var s string
		if err := json.Unmarshal(v, &s); err != nil {
			return "", err
		}
		return s, nil
	}
	return text, nil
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
