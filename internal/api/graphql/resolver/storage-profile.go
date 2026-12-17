package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/storageprofileapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
)

// storageProfileTypeName is the GraphQL type name of a storage profily, the type name of its Relay id.
const storageProfileTypeName = "StorageProfile"

func storageProfileID(id uuid.UUID) entity.StorageProfileID {
	return entity.NewID[entity.StorageProfileKind](id)
}

func storageProfileIDs(ids []uuid.UUID) []entity.StorageProfileID {
	out := make([]entity.StorageProfileID, len(ids))
	for i, id := range ids {
		out[i] = storageProfileID(id)
	}
	return out
}

// storageMountNode is the GraphQL enum value of a mount permission, the upper case of its name
// in the schemas.
func storageMountNode(m storageprofile.MountPermission) gen.VFolderMountPermission {
	return gen.VFolderMountPermission(strings.ToUpper(storageprofileapi.MountName(m)))
}

func storageProfileNode(v storageprofile.StorageProfile) *gen.StorageProfile {
	out := &gen.StorageProfile{
		ID:        compat.EncodeID(storageProfileTypeName, v.ID),
		EntityID:  v.ID.UUID(),
		Name:      v.Name,
		CreatedAt: v.CreatedAt,
		UpdatedAt: v.UpdatedAt,
	}
	if v.DefaultStorageVolumeID != nil {
		id := v.DefaultStorageVolumeID.UUID()
		out.DefaultStorageVolumeID = &id
	}
	if v.DefaultMountPermission != nil {
		m := storageMountNode(*v.DefaultMountPermission)
		out.DefaultMountPermission = &m
	}
	return out
}

func storageMountOf(op errcode.Operation, in gen.VFolderMountPermission) (storageprofile.MountPermission, error) {
	return storageprofileapi.ParseMount(op, strings.ToLower(string(in)))
}

func storageProfileCreateInput(in gen.CreateStorageProfileInput) (storageprofile.CreateInput, error) {
	out := storageprofile.CreateInput{Name: in.Name}
	if in.DefaultStorageVolumeID != nil {
		id := entity.NewID[entity.StorageVolumeKind](*in.DefaultStorageVolumeID)
		out.DefaultStorageVolumeID = &id
	}
	if in.DefaultMountPermission != nil {
		m, err := storageMountOf(errcode.Create, *in.DefaultMountPermission)
		if err != nil {
			return storageprofile.CreateInput{}, err
		}
		out.DefaultMountPermission = &m
	}
	return out, nil
}

// storageProfileUpdateInput converts an update input. A field left out is omitted and one sent
// as null is cleared.
func storageProfileUpdateInput(in gen.UpdateStorageProfileInput) (storageprofile.UpdateInput, error) {
	var out storageprofile.UpdateInput
	if in.Name != nil {
		out.Name = patch.Set(*in.Name)
	}
	if v, ok := in.DefaultStorageVolumeID.ValueOK(); ok {
		if v == nil {
			out.DefaultStorageVolumeID = patch.Null[entity.StorageVolumeID]()
		} else {
			out.DefaultStorageVolumeID = patch.Set(entity.NewID[entity.StorageVolumeKind](*v))
		}
	}
	if v, ok := in.DefaultMountPermission.ValueOK(); ok {
		if v == nil {
			out.DefaultMountPermission = patch.Null[storageprofile.MountPermission]()
		} else {
			m, err := storageMountOf(errcode.Update, *v)
			if err != nil {
				return storageprofile.UpdateInput{}, err
			}
			out.DefaultMountPermission = patch.Set(m)
		}
	}
	return out, nil
}

func storageProfilePayload(res query.Partial[entity.StorageProfileID, storageprofile.StorageProfile]) *gen.PartialBulkStorageProfilePayload {
	out := &gen.PartialBulkStorageProfilePayload{
		Successes: make([]*gen.StorageProfile, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, storageProfileNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: storageprofileapi.FailureMessage(f.Err)})
	}
	return out
}

func storageProfilePage(res query.Result[storageprofile.StorageProfile]) *gen.StorageProfilePage {
	out := &gen.StorageProfilePage{Items: make([]*gen.StorageProfile, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, storageProfileNode(v))
	}
	return out
}

func storageProfileOrders(keys []*gen.StorageProfileOrderBy) []query.Order[storageprofile.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[storageprofile.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[storageprofile.OrderField]{Field: storageprofile.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[storageprofile.OrderField]{Field: storageprofile.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func storageProfileBaseFilter(f gen.StorageProfileFilter) storageprofile.Filter {
	return storageprofile.Filter{
		EntityID:  uuidFilter(f.EntityID),
		Name:      stringFilter(f.Name),
		CreatedAt: timeFilter(f.CreatedAt),
	}
}

func storageProfileAdminFilter(f gen.AdminStorageProfileFilter) storageprofile.Filter {
	out := storageProfileBaseFilter(gen.StorageProfileFilter{EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = storageProfileNestedAdmin(f.And)
	out.Or = storageProfileNestedAdmin(f.Or)
	out.Not = storageProfileNestedAdmin(f.Not)
	return out
}

func storageProfileNestedAdmin(list []*gen.AdminStorageProfileFilter) []storageprofile.Filter {
	if list == nil {
		return nil
	}
	out := make([]storageprofile.Filter, len(list))
	for i, f := range list {
		out[i] = storageProfileAdminFilter(*f)
	}
	return out
}

func storageProfileScopedFilter(f gen.ScopedStorageProfileFilter) storageprofile.Filter {
	out := storageProfileBaseFilter(gen.StorageProfileFilter{EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = storageProfileNestedScoped(f.And)
	out.Or = storageProfileNestedScoped(f.Or)
	out.Not = storageProfileNestedScoped(f.Not)
	return out
}

func storageProfileNestedScoped(list []*gen.ScopedStorageProfileFilter) []storageprofile.Filter {
	if list == nil {
		return nil
	}
	out := make([]storageprofile.Filter, len(list))
	for i, f := range list {
		out[i] = storageProfileScopedFilter(*f)
	}
	return out
}

// storageProfileNodes is the batch function of the StorageProfile loader: it reads the storage
// policies of keys in one bulk get and answers one node per key, in the order of keys. One that
// is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) storageProfileNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.StorageProfileID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, storageProfileID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.StorageProfiles.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.StorageProfile, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = storageProfileNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
