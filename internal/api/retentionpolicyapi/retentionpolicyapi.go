// Package retentionpolicyapi holds the operations of the retention policy the REST handler and
// the GraphQL resolver call.
package retentionpolicyapi

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
)

// Ops are the operations of the retention policy the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[retentionpolicy.CreateInput, retentionpolicy.Policy]
	capability.Getter[entity.RetentionPolicyID, retentionpolicy.Policy]
	capability.Updater[entity.RetentionPolicyID, retentionpolicy.UpdateInput, retentionpolicy.UpdateItem, retentionpolicy.Policy]
	capability.Purger[entity.RetentionPolicyID, retentionpolicy.Policy]
	capability.GlobalOffsetSearcher[retentionpolicy.SearchInput, retentionpolicy.Policy]
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(retentionpolicy.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// FailureMessage is the reason of an item of a partial bulk operation that failed: the
// message of a 4xx error and the title of a 5xx error, as the problem response shows.
func FailureMessage(err error) string {
	status, body := problem.Of(err)
	if status >= http.StatusInternalServerError || body.Msg == "" {
		return body.Title
	}
	return body.Msg
}
