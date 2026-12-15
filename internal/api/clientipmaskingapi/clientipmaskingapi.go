// Package clientipmaskingapi holds the operations of the client IP masking policy the REST
// handler and the GraphQL resolver call.
package clientipmaskingapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Ops are the operations of the client IP masking policy the API calls. The store methods
// document the permission and the failures of each.
type Ops interface {
	capability.Creator[clientipmasking.CreateInput, clientipmasking.Policy]
	capability.Getter[entity.ClientIPMaskingPolicyID, clientipmasking.Policy]
	// Update changes one policy. The policy has no partial bulk update.
	Update(ctx context.Context, id entity.ClientIPMaskingPolicyID, in clientipmasking.UpdateInput) (clientipmasking.Policy, error)
	capability.Purger[entity.ClientIPMaskingPolicyID, clientipmasking.Policy]
	capability.GlobalOffsetSearcher[clientipmasking.SearchInput, clientipmasking.Policy]
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(clientipmasking.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
