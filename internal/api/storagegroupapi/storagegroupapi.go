// Package storagegroupapi holds the operations of the storage group and of the assignments of a
// storage policy and a storage profile the REST handler and the GraphQL resolvers call.
package storagegroupapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

// Ops are the operations of the storage group the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[storagegroup.CreateInput, storagegroup.StorageGroup]
	capability.Getter[entity.StorageGroupID, storagegroup.StorageGroup]
	capability.Updater[entity.StorageGroupID, storagegroup.UpdateInput, storagegroup.UpdateItem, storagegroup.StorageGroup]
	capability.Purger[entity.StorageGroupID, storagegroup.StorageGroup]
	capability.GlobalOffsetSearcher[storagegroup.SearchInput, storagegroup.StorageGroup]
	capability.GlobalAggregator[storagegroup.AggregateInput]
	// UserAssignmentLists reads the assignments of each user.
	UserAssignmentLists(ctx context.Context, ids []entity.UserID) (query.Partial[entity.UserID, storagegroup.UserAssignmentList], error)
	// DomainAssignmentLists reads the assignments of each domain.
	DomainAssignmentLists(ctx context.Context, ids []entity.DomainID) (query.Partial[entity.DomainID, storagegroup.DomainAssignmentList], error)
	// ProjectAssignmentLists reads the assignments of each project.
	ProjectAssignmentLists(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, storagegroup.ProjectAssignmentList], error)
	// ReplaceUserAssignments replaces all the assignments of a user.
	ReplaceUserAssignments(ctx context.Context, id entity.UserID, items []storagegroup.AssignmentInput) ([]storagegroup.UserAssignment, error)
	// ReplaceProjectAssignments replaces all the assignments of a project.
	ReplaceProjectAssignments(ctx context.Context, id entity.ProjectID, items []storagegroup.AssignmentInput) ([]storagegroup.ProjectAssignment, error)
	// ReplaceDomainAssignments replaces all the assignments of a domain.
	ReplaceDomainAssignments(ctx context.Context, id entity.DomainID, items []storagegroup.AssignmentInput) ([]storagegroup.DomainAssignment, error)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(storagegroup.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
