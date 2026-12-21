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
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Ops are the operations of the resource group the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[resourcegroup.CreateInput, resourcegroup.ResourceGroup]
	capability.Getter[entity.ResourceGroupID, resourcegroup.ResourceGroup]
	capability.Updater[entity.ResourceGroupID, resourcegroup.UpdateInput, resourcegroup.UpdateItem, resourcegroup.ResourceGroup]
	capability.Purger[entity.ResourceGroupID, resourcegroup.ResourceGroup]
	capability.GlobalOffsetSearcher[resourcegroup.SearchInput, resourcegroup.ResourceGroup]
	capability.ScopedOffsetSearcher[resourcegroup.Scope, resourcegroup.SearchInput, resourcegroup.ResourceGroup]
	capability.ParentLister[resourcegroup.Scope, resourcegroup.SearchInput, resourcegroup.ResourceGroup]
	capability.GlobalAggregator[resourcegroup.AggregateInput]
	// SearchUsable searches the active resource groups assigned to a project and to its
	// domain. It needs the READ of the project.
	SearchUsable(ctx context.Context, id entity.ProjectID, in resourcegroup.SearchInput) (query.Result[resourcegroup.ResourceGroup], error)
	// Info reads the resources of each resource group of ids from its alive agents.
	Info(ctx context.Context, ids []entity.ResourceGroupID) (query.Partial[entity.ResourceGroupID, resourcegroup.Info], error)
	// ListSessions reads one page of the session ids under each resource group of the input,
	// of the sessions the caller may read; a resource group the caller may not read is in Failed.
	ListSessions(ctx context.Context, in SessionListInput) (resourcegroup.SessionLists, error)
}

// SessionListInput is the input of Ops.ListSessions.
type SessionListInput = resourcegroup.SessionListInput[session.Filter, session.OrderField]

// RelationOps are the operations of the relation of resource groups and the scopes of one
// kind (domains, projects or users) the API calls. A link of a pair related already is a
// conflict, and an unlink or a read of a pair that is not related is not found.
type RelationOps[K resourcegroup.ScopeKind] interface {
	capability.Linker[resourcegroup.Relation[K]]
	capability.GlobalOffsetSearcher[resourcegroup.RelationSearchInput[K], resourcegroup.Relation[K]]
	// List reads one page of the relations under each resource group of the input in one read;
	// a resource group the caller may not read is in Failed.
	List(ctx context.Context, in resourcegroup.RelationListInput[K]) (query.Partial[entity.ResourceGroupID, resourcegroup.RelationList[K]], error)
}

// StorageVolumeOps are the operations of the relation of resource groups and storage volumes
// the API calls.
type StorageVolumeOps interface {
	Link(ctx context.Context, in resourcegroup.StorageVolumeLinkInput) (resourcegroup.StorageVolumeRelation, error)
	Unlink(ctx context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error)
	Update(ctx context.Context, in resourcegroup.StorageVolumeUpdateInput) (resourcegroup.StorageVolumeRelation, error)
	Enable(ctx context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error)
	Disable(ctx context.Context, p resourcegroup.StorageVolumePair) (resourcegroup.StorageVolumeRelation, error)
	BulkGet(ctx context.Context, items []resourcegroup.StorageVolumePair) (query.Partial[resourcegroup.StorageVolumePair, resourcegroup.StorageVolumeRelation], error)
	capability.GlobalOffsetSearcher[resourcegroup.StorageVolumeSearchInput, resourcegroup.StorageVolumeRelation]
	List(ctx context.Context, in resourcegroup.StorageVolumeListInput) (query.Partial[entity.ResourceGroupID, resourcegroup.StorageVolumeList], error)
}

// AssignmentOps replaces the resource policy and session profile assignments of the scopes of
// one kind.
type AssignmentOps[K resourcegroup.ScopeKind] interface {
	Replace(ctx context.Context, in resourcegroup.ReplaceAssignmentsInput[K]) ([]resourcegroup.Assignment[K], error)
}

// Stores are the stores the API of the resource group calls.
type Stores struct {
	ResourceGroups Ops
	Domains        RelationOps[entity.DomainKind]
	Projects       RelationOps[entity.ProjectKind]
	Users          RelationOps[entity.UserKind]
	StorageVolumes StorageVolumeOps

	DomainAssignments  AssignmentOps[entity.DomainKind]
	ProjectAssignments AssignmentOps[entity.ProjectKind]
	UserAssignments    AssignmentOps[entity.UserKind]
}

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
