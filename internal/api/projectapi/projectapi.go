package projectapi

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/capability"
	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/export"
	"github.com/lablup/backend.ai/internal/domain/project"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// Ops are the operations of the project the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[project.CreateInput, project.Project]
	capability.Getter[entity.ProjectID, project.Project]
	capability.Updater[entity.ProjectID, project.UpdateInput, project.UpdateItem, project.Project]
	capability.SoftDeleter[entity.ProjectID, project.Project]
	capability.Purger[entity.ProjectID, project.Project]
	capability.GlobalOffsetSearcher[project.SearchInput, project.Project]
	capability.ScopedOffsetSearcher[project.Scope, project.SearchInput, project.Project]
	capability.ParentLister[project.Scope, project.SearchInput, project.Project]
	capability.GlobalCursorSearcher[project.CursorInput, project.CursorPage]
	capability.GlobalExporter[project.ExportInput, project.Project]
	capability.ScopedExporter[project.Scope, project.ExportInput, project.Project]
	// MyExport streams the projects the acting user is in that the search of in matches to sink.
	MyExport(ctx context.Context, in project.ExportInput, sink export.Sink[project.Project]) error
	capability.GlobalAggregator[project.AggregateInput]
	// PartialBulkCreate creates each item; a failed item is in Failed with its index.
	PartialBulkCreate(ctx context.Context, items []project.CreateInput) (query.Partial[int, project.Project], error)
	// MySearch searches the projects the acting user is in.
	MySearch(ctx context.Context, in project.SearchInput) (query.Result[project.Project], error)
	// SearchDeployments searches the deployments of a project. A project in which the acting user
	// lacks the READ of the deployments has an empty page, not an error.
	SearchDeployments(ctx context.Context, id entity.ProjectID, in deployment.SearchInput) (query.Result[deployment.Deployment], error)
	// ResourceGroupAssignmentLists reads the resource group assignments of each project.
	ResourceGroupAssignmentLists(ctx context.Context, ids []entity.ProjectID) (query.Partial[entity.ProjectID, resourcegroup.ProjectAssignmentList], error)
	// Join puts the users on the project and returns the users that joined; Leave takes them
	// off and returns the users that were on it.
	Join(ctx context.Context, in project.MembershipInput) ([]entity.UserID, error)
	Leave(ctx context.Context, in project.MembershipInput) ([]entity.UserID, error)
}

// InvalidInput is the error of a request whose input breaks a rule the schema cannot state.
func InvalidInput(op errcode.Operation, msg string) error {
	return errcode.NewEntity(project.Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// InvalidFilter is the error of a filter operator the search does not support.
func InvalidFilter(msg string) error {
	return errcode.NewEntity(project.Type(), errcode.Search, errcode.InvalidInput).WithMsg(msg)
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
