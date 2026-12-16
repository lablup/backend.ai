package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourcegroup"
)

// resourceAssignmentLoaders are the loaders of `User.resourceGroupAssignments` and
// `Project.resourceGroupAssignments`. The fields have no arguments, so each loader has one
// argument set and reads all its parents with one store call.
type resourceAssignmentLoaders struct {
	users    *listLoader[uuid.UUID, struct{}, []*gen.UserResourceGroupAssignment]
	projects *listLoader[uuid.UUID, struct{}, []*gen.ProjectResourceGroupAssignment]
}

func newResourceAssignmentLoaders(r *Resolver, opts ...dataloadgen.Option) *resourceAssignmentLoaders {
	return &resourceAssignmentLoaders{
		users:    newListLoader(r.userResourceAssignments, opts...),
		projects: newListLoader(r.projectResourceAssignments, opts...),
	}
}

func userResourceAssignmentNode(a resourcegroup.UserAssignment) *gen.UserResourceGroupAssignment {
	return &gen.UserResourceGroupAssignment{
		UserID: a.ScopeID.UUID(), ResourceGroupID: a.ResourceGroupID.UUID(),
		ResourcePolicyID: uuidPtr(a.ResourcePolicyID), SessionProfileID: uuidPtr(a.SessionProfileID),
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func projectResourceAssignmentNode(a resourcegroup.ProjectAssignment) *gen.ProjectResourceGroupAssignment {
	return &gen.ProjectResourceGroupAssignment{
		ProjectID: a.ScopeID.UUID(), ResourceGroupID: a.ResourceGroupID.UUID(),
		ResourcePolicyID: uuidPtr(a.ResourcePolicyID), SessionProfileID: uuidPtr(a.SessionProfileID),
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func (r *Resolver) userResourceAssignments(ctx context.Context, parents []uuid.UUID, _ struct{}) (listPages[uuid.UUID, []*gen.UserResourceGroupAssignment], error) {
	res, err := r.Users.ResourceGroupAssignmentLists(ctx, userIDs(parents))
	if err != nil {
		return listPages[uuid.UUID, []*gen.UserResourceGroupAssignment]{}, err
	}
	pages := make(map[uuid.UUID][]*gen.UserResourceGroupAssignment, len(res.Successes))
	for _, list := range res.Successes {
		nodes := make([]*gen.UserResourceGroupAssignment, len(list.Items))
		for j, a := range list.Items {
			nodes[j] = userResourceAssignmentNode(a)
		}
		pages[list.UserID.UUID()] = nodes
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	return listPages[uuid.UUID, []*gen.UserResourceGroupAssignment]{Pages: pages, Failed: failed}, nil
}

func (r *Resolver) projectResourceAssignments(ctx context.Context, parents []uuid.UUID, _ struct{}) (listPages[uuid.UUID, []*gen.ProjectResourceGroupAssignment], error) {
	res, err := r.Projects.ResourceGroupAssignmentLists(ctx, projectIDs(parents))
	if err != nil {
		return listPages[uuid.UUID, []*gen.ProjectResourceGroupAssignment]{}, err
	}
	pages := make(map[uuid.UUID][]*gen.ProjectResourceGroupAssignment, len(res.Successes))
	for _, list := range res.Successes {
		nodes := make([]*gen.ProjectResourceGroupAssignment, len(list.Items))
		for j, a := range list.Items {
			nodes[j] = projectResourceAssignmentNode(a)
		}
		pages[list.ProjectID.UUID()] = nodes
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	return listPages[uuid.UUID, []*gen.ProjectResourceGroupAssignment]{Pages: pages, Failed: failed}, nil
}

// userLinkedNode reads the node of the type typeName that id names, through the loader of the
// request. A missing id or an unreadable node is nil; a node type with no loader is an
// internal error.
func userLinkedNode[T any](ctx context.Context, r *Resolver, typeName string, id *uuid.UUID) (*T, error) {
	if id == nil {
		return nil, nil
	}
	loader := r.loadersOf(ctx).nodes[typeName]
	if loader == nil {
		return nil, errcode.NewEntity(entity.Type(typeName), errcode.Read, errcode.Internal).WithMsg("no loader of the node type " + typeName)
	}
	n, err := loader.Load(ctx, nodeKey{First: *id})
	if err != nil {
		return nil, err
	}
	v, _ := any(n).(*T)
	return v, nil
}
