// Package resourcepolicyapi holds the operations of the resource policy the REST handler and
// the GraphQL resolvers call, and the errors of a request that breaks a rule the schema cannot
// state.
package resourcepolicyapi

import (
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcepolicy"
)

// Ops are the operations of the resource policy the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[resourcepolicy.CreateInput, resourcepolicy.ResourcePolicy]
	capability.Getter[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]
	capability.Updater[entity.ResourcePolicyID, resourcepolicy.UpdateInput, resourcepolicy.UpdateItem, resourcepolicy.ResourcePolicy]
	capability.Purger[entity.ResourcePolicyID, resourcepolicy.ResourcePolicy]
	capability.GlobalOffsetSearcher[resourcepolicy.SearchInput, resourcepolicy.ResourcePolicy]
	capability.ScopedOffsetSearcher[resourcepolicy.Scope, resourcepolicy.SearchInput, resourcepolicy.ResourcePolicy]
	capability.GlobalAggregator[resourcepolicy.AggregateInput]
}

// UnsupportedRelationFilter is the message of a filter on the users, projects and domains of a
// resource policy, which is not supported yet.
const UnsupportedRelationFilter = "the filters on users, projects and domains are not supported"

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(resourcepolicy.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(resourcepolicy.Type(), op, errcode.InvalidInput).WithMsg(msg)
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
