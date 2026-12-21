package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/storagepolicyapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagepolicy"
)

// storagePolicyTypeName is the GraphQL type name of a storage policy, the type name of its Relay id.
const storagePolicyTypeName = "StoragePolicy"

func storagePolicyID(id uuid.UUID) entity.StoragePolicyID {
	return entity.NewID[entity.StoragePolicyKind](id)
}

func storagePolicyIDs(ids []uuid.UUID) []entity.StoragePolicyID {
	out := make([]entity.StoragePolicyID, len(ids))
	for i, id := range ids {
		out[i] = storagePolicyID(id)
	}
	return out
}

// storagePermissionNode is the GraphQL enum value of a permission, the upper case of its name
// in the schemas.
func storagePermissionNode(p storagepolicy.Permission) gen.StorageVolumePermission {
	return gen.StorageVolumePermission(strings.ToUpper(storagepolicyapi.PermissionName(p)))
}

func storagePolicyNode(v storagepolicy.StoragePolicy) *gen.StoragePolicy {
	perms := make([]gen.StorageVolumePermission, len(v.Permissions))
	for i, p := range v.Permissions {
		perms[i] = storagePermissionNode(p)
	}
	return &gen.StoragePolicy{
		ID:                compat.EncodeID(storagePolicyTypeName, v.ID),
		EntityID:          v.ID.UUID(),
		Name:              v.Name,
		MaxVfolderCount:   v.MaxVfolderCount,
		MaxQuotaScopeSize: v.MaxQuotaScopeSize,
		Permissions:       perms,
		IsUserDefault:     v.IsUserDefault,
		IsProjectDefault:  v.IsProjectDefault,
		CreatedAt:         v.CreatedAt,
		UpdatedAt:         v.UpdatedAt,
	}
}

func storagePermissionsOf(op errcode.Operation, in []gen.StorageVolumePermission) ([]storagepolicy.Permission, error) {
	if in == nil {
		return nil, nil
	}
	names := make([]string, len(in))
	for i, p := range in {
		names[i] = strings.ToLower(string(p))
	}
	return storagepolicyapi.ParsePermissions(op, names)
}

func storagePolicyCreateInput(in gen.CreateStoragePolicyInput) (storagepolicy.CreateInput, error) {
	perms, err := storagePermissionsOf(errcode.Create, in.Permissions)
	if err != nil {
		return storagepolicy.CreateInput{}, err
	}
	return storagepolicy.CreateInput{
		Name: in.Name, MaxVfolderCount: in.MaxVfolderCount, MaxQuotaScopeSize: in.MaxQuotaScopeSize, Permissions: perms,
	}, nil
}

// storagePolicyUpdateInput converts an update input. A limit left out is omitted and one sent
// as null is cleared; permissions that are nil or left out stay.
func storagePolicyUpdateInput(in gen.UpdateStoragePolicyInput) (storagepolicy.UpdateInput, error) {
	var out storagepolicy.UpdateInput
	if v, ok := in.MaxVfolderCount.ValueOK(); ok {
		if v == nil {
			out.MaxVfolderCount = patch.Null[int]()
		} else {
			out.MaxVfolderCount = patch.Set(*v)
		}
	}
	if v, ok := in.MaxQuotaScopeSize.ValueOK(); ok {
		if v == nil {
			out.MaxQuotaScopeSize = patch.Null[int64]()
		} else {
			out.MaxQuotaScopeSize = patch.Set(*v)
		}
	}
	perms, err := storagePermissionsOf(errcode.Update, in.Permissions)
	if err != nil {
		return storagepolicy.UpdateInput{}, err
	}
	out.Permissions = perms
	if in.IsUserDefault != nil {
		out.IsUserDefault = patch.Set(*in.IsUserDefault)
	}
	if in.IsProjectDefault != nil {
		out.IsProjectDefault = patch.Set(*in.IsProjectDefault)
	}
	return out, nil
}

func storagePolicyPayload(res query.Partial[entity.StoragePolicyID, storagepolicy.StoragePolicy]) *gen.PartialBulkStoragePolicyPayload {
	out := &gen.PartialBulkStoragePolicyPayload{
		Successes: make([]*gen.StoragePolicy, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, storagePolicyNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: storagepolicyapi.FailureMessage(f.Err)})
	}
	return out
}

func storagePolicyPage(res query.Result[storagepolicy.StoragePolicy]) *gen.StoragePolicyPage {
	out := &gen.StoragePolicyPage{Items: make([]*gen.StoragePolicy, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, storagePolicyNode(v))
	}
	return out
}

func storagePolicyOrders(keys []*gen.StoragePolicyOrderBy) []query.Order[storagepolicy.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[storagepolicy.OrderField], 0, len(keys))
	for _, k := range keys {
		switch {
		case k.CreatedAt != nil:
			out = append(out, query.Order[storagepolicy.OrderField]{Field: storagepolicy.OrderCreatedAt, Direction: orderDirection(*k.CreatedAt)})
		case k.Name != nil:
			out = append(out, query.Order[storagepolicy.OrderField]{Field: storagepolicy.OrderName, Direction: orderDirection(*k.Name)})
		}
	}
	return out
}

func storagePolicyBaseFilter(f gen.StoragePolicyFilter) storagepolicy.Filter {
	return storagepolicy.Filter{
		EntityID:  uuidFilter(f.EntityID),
		Name:      stringFilter(f.Name),
		CreatedAt: timeFilter(f.CreatedAt),
	}
}

func storagePolicyAdminFilter(f gen.AdminStoragePolicyFilter) storagepolicy.Filter {
	out := storagePolicyBaseFilter(gen.StoragePolicyFilter{EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = storagePolicyNestedAdmin(f.And)
	out.Or = storagePolicyNestedAdmin(f.Or)
	out.Not = storagePolicyNestedAdmin(f.Not)
	return out
}

func storagePolicyNestedAdmin(list []*gen.AdminStoragePolicyFilter) []storagepolicy.Filter {
	if list == nil {
		return nil
	}
	out := make([]storagepolicy.Filter, len(list))
	for i, f := range list {
		out[i] = storagePolicyAdminFilter(*f)
	}
	return out
}

func storagePolicyScopedFilter(f gen.ScopedStoragePolicyFilter) storagepolicy.Filter {
	out := storagePolicyBaseFilter(gen.StoragePolicyFilter{EntityID: f.EntityID, Name: f.Name, CreatedAt: f.CreatedAt})
	out.Labels = entityLabelRelationFilter(f.Labels)
	out.And = storagePolicyNestedScoped(f.And)
	out.Or = storagePolicyNestedScoped(f.Or)
	out.Not = storagePolicyNestedScoped(f.Not)
	return out
}

func storagePolicyNestedScoped(list []*gen.ScopedStoragePolicyFilter) []storagepolicy.Filter {
	if list == nil {
		return nil
	}
	out := make([]storagepolicy.Filter, len(list))
	for i, f := range list {
		out[i] = storagePolicyScopedFilter(*f)
	}
	return out
}

// storagePolicyNodes is the batch function of the StoragePolicy loader: it reads the storage
// policies of keys in one bulk get and answers one node per key, in the order of keys. One that
// is missing or unreadable, and a key that is not of a row, is a nil node.
func (r *Resolver) storagePolicyNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.StoragePolicyID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, storagePolicyID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.StoragePolicies.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.StoragePolicy, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = storagePolicyNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
