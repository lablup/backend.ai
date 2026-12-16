package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/entity"
)

// storageAssignmentLoaders are the loaders of `User.storageGroupAssignments` and
// `Project.storageGroupAssignments` and `Domain.storageGroupAssignments`. The fields have no arguments, so each loader has one
// argument set and reads all its parents with one store call.
type storageAssignmentLoaders struct {
	users    *listLoader[uuid.UUID, struct{}, []*gen.UserStorageGroupAssignment]
	projects *listLoader[uuid.UUID, struct{}, []*gen.ProjectStorageGroupAssignment]
	domains  *listLoader[uuid.UUID, struct{}, []*gen.DomainStorageGroupAssignment]
}

func newStorageAssignmentLoaders(r *Resolver, opts ...dataloadgen.Option) *storageAssignmentLoaders {
	return &storageAssignmentLoaders{
		users:    newListLoader(r.userStorageAssignments, opts...),
		projects: newListLoader(r.projectStorageAssignments, opts...),
		domains:  newListLoader(r.domainStorageAssignments, opts...),
	}
}

func (r *Resolver) userStorageAssignments(ctx context.Context, parents []uuid.UUID, _ struct{}) (listPages[uuid.UUID, []*gen.UserStorageGroupAssignment], error) {
	ids := make([]entity.UserID, len(parents))
	for i, p := range parents {
		ids[i] = entity.NewID[entity.UserKind](p)
	}
	res, err := r.StorageGroups.UserAssignmentLists(ctx, ids)
	if err != nil {
		return listPages[uuid.UUID, []*gen.UserStorageGroupAssignment]{}, err
	}
	pages := make(map[uuid.UUID][]*gen.UserStorageGroupAssignment, len(res.Successes))
	for _, list := range res.Successes {
		nodes := make([]*gen.UserStorageGroupAssignment, len(list.Items))
		for j, a := range list.Items {
			nodes[j] = userStorageAssignmentNode(a)
		}
		pages[list.UserID.UUID()] = nodes
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	return listPages[uuid.UUID, []*gen.UserStorageGroupAssignment]{Pages: pages, Failed: failed}, nil
}

func (r *Resolver) projectStorageAssignments(ctx context.Context, parents []uuid.UUID, _ struct{}) (listPages[uuid.UUID, []*gen.ProjectStorageGroupAssignment], error) {
	ids := make([]entity.ProjectID, len(parents))
	for i, p := range parents {
		ids[i] = entity.NewID[entity.ProjectKind](p)
	}
	res, err := r.StorageGroups.ProjectAssignmentLists(ctx, ids)
	if err != nil {
		return listPages[uuid.UUID, []*gen.ProjectStorageGroupAssignment]{}, err
	}
	pages := make(map[uuid.UUID][]*gen.ProjectStorageGroupAssignment, len(res.Successes))
	for _, list := range res.Successes {
		nodes := make([]*gen.ProjectStorageGroupAssignment, len(list.Items))
		for j, a := range list.Items {
			nodes[j] = projectStorageAssignmentNode(a)
		}
		pages[list.ProjectID.UUID()] = nodes
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	return listPages[uuid.UUID, []*gen.ProjectStorageGroupAssignment]{Pages: pages, Failed: failed}, nil
}

func (r *Resolver) domainStorageAssignments(ctx context.Context, parents []uuid.UUID, _ struct{}) (listPages[uuid.UUID, []*gen.DomainStorageGroupAssignment], error) {
	ids := make([]entity.DomainID, len(parents))
	for i, p := range parents {
		ids[i] = entity.NewID[entity.DomainKind](p)
	}
	res, err := r.StorageGroups.DomainAssignmentLists(ctx, ids)
	if err != nil {
		return listPages[uuid.UUID, []*gen.DomainStorageGroupAssignment]{}, err
	}
	pages := make(map[uuid.UUID][]*gen.DomainStorageGroupAssignment, len(res.Successes))
	for _, list := range res.Successes {
		nodes := make([]*gen.DomainStorageGroupAssignment, len(list.Items))
		for j, a := range list.Items {
			nodes[j] = domainStorageAssignmentNode(a)
		}
		pages[list.DomainID.UUID()] = nodes
	}
	failed := make(map[uuid.UUID]error, len(res.Failed))
	for _, f := range res.Failed {
		failed[f.ID.UUID()] = f.Err
	}
	return listPages[uuid.UUID, []*gen.DomainStorageGroupAssignment]{Pages: pages, Failed: failed}, nil
}
