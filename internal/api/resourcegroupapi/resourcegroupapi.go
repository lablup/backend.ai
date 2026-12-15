package resourcegroupapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// Ops are the operations of the resource group the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[resourcegroup.CreateInput, resourcegroup.ResourceGroup]
	capability.Getter[entity.ResourceGroupID, resourcegroup.ResourceGroup]
	capability.Updater[entity.ResourceGroupID, resourcegroup.UpdateInput, resourcegroup.UpdateItem, resourcegroup.ResourceGroup]
	capability.Purger[entity.ResourceGroupID, resourcegroup.ResourceGroup]
	capability.GlobalOffsetSearcher[resourcegroup.SearchInput, resourcegroup.ResourceGroup]
	capability.GlobalAggregator[resourcegroup.AggregateInput]
	// Info reads the resources of each resource group of ids from its alive agents.
	Info(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.Info], error)
}

// Stores are the stores the API of the resource group calls.
type Stores struct {
	ResourceGroups Ops
}

// UnsupportedStringOperators is the message of a string filter that sets a list operator
// (in, not_in and the case-insensitive ones): query.StringFilter has none.
const UnsupportedStringOperators = "the list operators of a string filter (in, notIn, iIn, iNotIn) are not supported"

// UnsupportedRelationFilter is the message of a filter on the relations of a resource group
// (domains, projects, users, sessions, deployments), which are not supported yet.
const UnsupportedRelationFilter = "the filters on domains, projects, users, sessions and deployments are not supported"

// UnsupportedGroup is the message of a group by a boolean field: the aggregate groups by the
// scheduling profile only.
const UnsupportedGroup = "the resource group aggregate groups by schedulingProfileId only"

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(resourcegroup.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(resourcegroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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

// InfoByID returns the resources of the resource groups of res that were read, by id.
func InfoByID(res query.Partial[entity.ResourceGroupID, resourcegroup.Info]) map[entity.ResourceGroupID]resourcegroup.Info {
	out := make(map[entity.ResourceGroupID]resourcegroup.Info, len(res.Successes))
	for _, in := range res.Successes {
		out[in.ID] = in
	}
	return out
}

// FirstFailure returns the error of the first failed resource group, or nil.
func FirstFailure(res query.Partial[entity.ResourceGroupID, resourcegroup.Info]) error {
	if len(res.Failed) == 0 {
		return nil
	}
	return res.Failed[0].Err
}

// DeniedFailures splits the failures of reading the resources after a write. The write is
// committed, so a resource group whose resources the acting user may not read (the read
// needs READ, the write another operation) is answered with empty resources: its error is
// in the first return value for the caller to report. Any other failure is the second.
func DeniedFailures(res query.Partial[entity.ResourceGroupID, resourcegroup.Info]) ([]error, error) {
	var denied []error
	for _, f := range res.Failed {
		if status, _ := problem.Of(f.Err); status == http.StatusForbidden {
			denied = append(denied, f.Err)
			continue
		}
		return nil, f.Err
	}
	return denied, nil
}
