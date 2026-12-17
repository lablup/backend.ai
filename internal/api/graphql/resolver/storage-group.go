package resolver

import (
	"context"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/storagegroupapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagegroup"
)

// storageGroupTypeName is the GraphQL type name of a storage groupy, the type name of its Relay id.
const storageGroupTypeName = "StorageGroup"

func storageGroupID(id uuid.UUID) entity.StorageGroupID {
	return entity.NewID[entity.StorageGroupKind](id)
}

func storageGroupIDs(ids []uuid.UUID) []entity.StorageGroupID {
	out := make([]entity.StorageGroupID, len(ids))
	for i, id := range ids {
		out[i] = storageGroupID(id)
	}
	return out
}

func storageGroupNode(v storagegroup.StorageGroup) *gen.StorageGroup {
	return &gen.StorageGroup{
		ID:        compat.EncodeID(storageGroupTypeName, v.ID),
		EntityID:  v.ID.UUID(),
		Name:      v.Name,
		CreatedAt: v.CreatedAt,
		UpdatedAt: v.UpdatedAt,
	}
}

func storageGroupUpdateInput(in gen.UpdateStorageGroupInput) storagegroup.UpdateInput {
	var out storagegroup.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	return out
}

func storageGroupPayload(res query.Partial[entity.StorageGroupID, storagegroup.StorageGroup]) *gen.PartialBulkStorageGroupPayload {
	out := &gen.PartialBulkStorageGroupPayload{
		Successes: make([]*gen.StorageGroup, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, storageGroupNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: storagegroupapi.FailureMessage(f.Err)})
	}
	return out
}

func storageGroupPage(res query.Result[storagegroup.StorageGroup]) *gen.StorageGroupPage {
	out := &gen.StorageGroupPage{Items: make([]*gen.StorageGroup, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, storageGroupNode(v))
	}
	return out
}

func storageGroupOrders(keys []*gen.StorageGroupOrderBy) []query.Order[storagegroup.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[storagegroup.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[storagegroup.OrderField]{Field: storagegroup.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[storagegroup.OrderField]{Field: storagegroup.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func storageGroupBaseFilter(f gen.StorageGroupFilter) storagegroup.Filter {
	return storagegroup.Filter{
		EntityID:  uuidFilter(f.EntityID),
		Name:      stringFilter(f.Name),
		CreatedAt: timeFilter(f.CreatedAt),
	}
}

func storageGroupAdminFilter(f gen.AdminStorageGroupFilter) storagegroup.Filter {
	out := storageGroupBaseFilter(gen.StorageGroupFilter{EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = storageGroupNestedAdmin(f.And)
	out.Or = storageGroupNestedAdmin(f.Or)
	out.Not = storageGroupNestedAdmin(f.Not)
	return out
}

func storageGroupNestedAdmin(list []*gen.AdminStorageGroupFilter) []storagegroup.Filter {
	if list == nil {
		return nil
	}
	out := make([]storagegroup.Filter, len(list))
	for i, f := range list {
		out[i] = storageGroupAdminFilter(*f)
	}
	return out
}

// storageGroupNodes is the batch function of the StorageGroup loader: it reads the storage
// policies of keys in one bulk get and answers one node per key, in the order of keys. One that
// is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) storageGroupNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.StorageGroupID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, storageGroupID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.StorageGroups.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.StorageGroup, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = storageGroupNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

func storageAssignmentInputs(items []*gen.StorageGroupAssignmentInput) []storagegroup.AssignmentInput {
	out := make([]storagegroup.AssignmentInput, len(items))
	for i, it := range items {
		out[i] = storagegroup.AssignmentInput{StorageGroupID: storageGroupID(it.StorageGroupID)}
		if it.StoragePolicyID != nil {
			id := storagePolicyID(*it.StoragePolicyID)
			out[i].StoragePolicyID = &id
		}
		if it.StorageProfileID != nil {
			id := storageProfileID(*it.StorageProfileID)
			out[i].StorageProfileID = &id
		}
	}
	return out
}

func optUUID[K entity.Kind](id *entity.ID[K]) *uuid.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func userStorageAssignmentNode(a storagegroup.UserAssignment) *gen.UserStorageGroupAssignment {
	return &gen.UserStorageGroupAssignment{
		UserID: a.UserID.UUID(), StorageGroupID: a.StorageGroupID.UUID(),
		StoragePolicyID: optUUID(a.StoragePolicyID), StorageProfileID: optUUID(a.StorageProfileID),
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func projectStorageAssignmentNode(a storagegroup.ProjectAssignment) *gen.ProjectStorageGroupAssignment {
	return &gen.ProjectStorageGroupAssignment{
		ProjectID: a.ProjectID.UUID(), StorageGroupID: a.StorageGroupID.UUID(),
		StoragePolicyID: optUUID(a.StoragePolicyID), StorageProfileID: optUUID(a.StorageProfileID),
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func domainStorageAssignmentNode(a storagegroup.DomainAssignment) *gen.DomainStorageGroupAssignment {
	return &gen.DomainStorageGroupAssignment{
		DomainID: a.DomainID.UUID(), StorageGroupID: a.StorageGroupID.UUID(),
		StoragePolicyID: optUUID(a.StoragePolicyID), StorageProfileID: optUUID(a.StorageProfileID),
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

// storageGroupOf, storagePolicyOf and storageProfileOf read the node an assignment names,
// through the loader of the request. A missing id or an unreadable node is nil.
func (r *Resolver) storageGroupOf(ctx context.Context, id uuid.UUID) (*gen.StorageGroup, error) {
	n, err := r.loadersOf(ctx).nodes[storageGroupTypeName].Load(ctx, nodeKey{First: id})
	if err != nil {
		return nil, err
	}
	v, _ := n.(*gen.StorageGroup)
	return v, nil
}

func (r *Resolver) storagePolicyOf(ctx context.Context, id *uuid.UUID) (*gen.StoragePolicy, error) {
	if id == nil {
		return nil, nil
	}
	n, err := r.loadersOf(ctx).nodes[storagePolicyTypeName].Load(ctx, nodeKey{First: *id})
	if err != nil {
		return nil, err
	}
	v, _ := n.(*gen.StoragePolicy)
	return v, nil
}

func (r *Resolver) storageProfileOf(ctx context.Context, id *uuid.UUID) (*gen.StorageProfile, error) {
	if id == nil {
		return nil, nil
	}
	n, err := r.loadersOf(ctx).nodes[storageProfileTypeName].Load(ctx, nodeKey{First: *id})
	if err != nil {
		return nil, err
	}
	v, _ := n.(*gen.StorageProfile)
	return v, nil
}
