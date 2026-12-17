package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/storagebackendapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagebackend"
)

// storageBackendResolvers is the part of the Resolver the StorageBackend resolvers read: its
// Ops and its node loaders.
type storageBackendResolvers struct {
	// StorageBackends runs the operations of the storage backend and of its type.
	StorageBackends storagebackendapi.Ops
}

// UseStorageBackends sets the Ops of the storage backend and of its type.
func (r *Resolver) UseStorageBackends(ops storagebackendapi.Ops) { r.StorageBackends = ops }

func (*storageBackendResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[storageBackendTypeName] = dataloadgen.NewLoader(r.storageBackendNodes, opts...)
	nodes[storageBackendTypeTypeName] = dataloadgen.NewLoader(r.storageBackendTypeNodes, opts...)
}

// storageBackendTypeName is the GraphQL type name of a storage backend, the type name of its
// Relay id.
const storageBackendTypeName = "StorageBackend"

// storageBackendTypeTypeName is the GraphQL type name of a storage backend type.
const storageBackendTypeTypeName = "StorageBackendType"

func storageBackendID(id uuid.UUID) entity.StorageBackendID {
	return entity.NewID[entity.StorageBackendKind](id)
}

func storageBackendTypeID(id uuid.UUID) entity.StorageBackendTypeID {
	return entity.NewID[entity.StorageBackendTypeKind](id)
}

func storageBackendNode(v storagebackend.Backend) *gen.StorageBackend {
	return &gen.StorageBackend{
		ID:                   compat.EncodeID(storageBackendTypeName, v.ID),
		EntityID:             v.ID.UUID(),
		Name:                 v.Name,
		StorageBackendTypeID: v.StorageBackendTypeID.UUID(),
		CreatedAt:            v.CreatedAt,
		UpdatedAt:            v.UpdatedAt,
	}
}

func storageBackendTypeNode(v storagebackend.BackendType) *gen.StorageBackendType {
	caps := v.Capabilities
	if caps == nil {
		caps = []string{}
	}
	return &gen.StorageBackendType{
		ID:           compat.EncodeID(storageBackendTypeTypeName, v.ID),
		EntityID:     v.ID.UUID(),
		Name:         v.Name,
		Capabilities: caps,
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
}

func storageBackendOrders[K any](keys []K, dirs func(K) [3]*gen.OrderDirection) []query.Order[storagebackend.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[storagebackend.OrderField], 0, len(keys))
	for _, k := range keys {
		d := dirs(k)
		for i, field := range []storagebackend.OrderField{storagebackend.OrderName, storagebackend.OrderCreatedAt, storagebackend.OrderUpdatedAt} {
			if d[i] != nil {
				out = append(out, query.Order[storagebackend.OrderField]{Field: field, Direction: orderDirection(*d[i])})
			}
		}
	}
	return out
}

func adminStorageBackendFilter(f gen.AdminStorageBackendFilter) storagebackend.Filter {
	out := storagebackend.Filter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), StorageBackendTypeID: uuidFilter(f.StorageBackendTypeID),
		CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt), Labels: entityLabelRelationFilter(f.Labels),
	}
	for _, m := range []struct {
		dst *[]storagebackend.Filter
		src []*gen.AdminStorageBackendFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]storagebackend.Filter, len(m.src))
		for i, n := range m.src {
			list[i] = adminStorageBackendFilter(*n)
		}
		*m.dst = list
	}
	return out
}

func adminStorageBackendTypeFilter(f gen.AdminStorageBackendTypeFilter) storagebackend.TypeFilter {
	out := storagebackend.TypeFilter{
		EntityID: uuidFilter(f.EntityID), Name: stringFilter(f.Name), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
	for _, m := range []struct {
		dst *[]storagebackend.TypeFilter
		src []*gen.AdminStorageBackendTypeFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]storagebackend.TypeFilter, len(m.src))
		for i, n := range m.src {
			list[i] = adminStorageBackendTypeFilter(*n)
		}
		*m.dst = list
	}
	return out
}

// storageBackendNodes is the batch function of the StorageBackend loader: it reads the backends
// of keys in one bulk get and answers one node per key, in the order of keys. A backend that is
// missing or unreadable is a nil node and no error.
func (r *Resolver) storageBackendNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.StorageBackendID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, storageBackendID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.StorageBackends.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.StorageBackend, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = storageBackendNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// storageBackendTypeNodes is the batch function of the StorageBackendType loader.
func (r *Resolver) storageBackendTypeNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.StorageBackendTypeID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, storageBackendTypeID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.StorageBackends.BulkGetTypes(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.StorageBackendType, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = storageBackendTypeNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}
