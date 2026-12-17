package resolver

import (
	"context"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/storagenamespaceapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagenamespace"
)

// storageNamespaceResolvers is the part of the Resolver the StorageNamespace resolvers read: its
// Ops and its node loaders.
type storageNamespaceResolvers struct {
	// StorageNamespaces runs the operations of the storage namespace.
	StorageNamespaces storagenamespaceapi.Ops
}

// UseStorageNamespaces sets the Ops of the storage namespace.
func (r *Resolver) UseStorageNamespaces(ops storagenamespaceapi.Ops) { r.StorageNamespaces = ops }

func (*storageNamespaceResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[storageNamespaceTypeName] = dataloadgen.NewLoader(r.storageNamespaceNodes, opts...)
}

// storageNamespaceTypeName is the GraphQL type name of a storage namespace, the type name of its
// Relay id.
const storageNamespaceTypeName = "StorageNamespace"

func storageNamespaceID(id uuid.UUID) entity.StorageNamespaceID {
	return entity.NewID[entity.StorageNamespaceKind](id)
}

func storageNamespaceIDs(ids []uuid.UUID) []entity.StorageNamespaceID {
	out := make([]entity.StorageNamespaceID, len(ids))
	for i, id := range ids {
		out[i] = storageNamespaceID(id)
	}
	return out
}

func storageNamespaceNode(v storagenamespace.Namespace) *gen.StorageNamespace {
	return &gen.StorageNamespace{
		ID:                compat.EncodeID(storageNamespaceTypeName, v.ID),
		EntityID:          v.ID.UUID(),
		ArtifactStorageID: v.ArtifactStorageID.UUID(),
		Namespace:         v.Namespace,
		CreatedAt:         v.CreatedAt,
		UpdatedAt:         v.UpdatedAt,
	}
}

func storageNamespacePage(res query.Result[storagenamespace.Namespace]) *gen.StorageNamespacePage {
	out := &gen.StorageNamespacePage{Items: make([]*gen.StorageNamespace, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, storageNamespaceNode(v))
	}
	return out
}

func storageNamespacePayload(res query.Partial[entity.StorageNamespaceID, storagenamespace.Namespace]) *gen.PartialBulkStorageNamespacePayload {
	out := &gen.PartialBulkStorageNamespacePayload{
		Successes: make([]*gen.StorageNamespace, 0, len(res.Successes)),
		Failed:    make([]*gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, storageNamespaceNode(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, &gen.PartialBulkFailure{ID: f.ID.UUID(), Message: storagenamespaceapi.FailureMessage(f.Err)})
	}
	return out
}

func storageNamespaceOrders(keys []*gen.StorageNamespaceOrderBy) []query.Order[storagenamespace.OrderField] {
	if keys == nil {
		return nil
	}
	out := make([]query.Order[storagenamespace.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field storagenamespace.OrderField
			dir   *gen.OrderDirection
		}{
			{storagenamespace.OrderCreatedAt, k.CreatedAt}, {storagenamespace.OrderUpdatedAt, k.UpdatedAt},
			{storagenamespace.OrderNamespace, k.Namespace},
		} {
			if e.dir != nil {
				out = append(out, query.Order[storagenamespace.OrderField]{Field: e.field, Direction: orderDirection(*e.dir)})
			}
		}
	}
	return out
}

// plainStorageNamespaceFilter converts the filter the nested field takes.
func plainStorageNamespaceFilter(f gen.StorageNamespaceFilter) storagenamespace.Filter {
	return storagenamespace.Filter{
		EntityID: uuidFilter(f.EntityID), ArtifactStorageID: uuidFilter(f.ArtifactStorageID),
		Namespace: stringFilter(f.Namespace), CreatedAt: timeFilter(f.CreatedAt), UpdatedAt: timeFilter(f.UpdatedAt),
	}
}

func adminStorageNamespaceFilter(f gen.AdminStorageNamespaceFilter) storagenamespace.Filter {
	out := plainStorageNamespaceFilter(gen.StorageNamespaceFilter{
		EntityID: f.EntityID, ArtifactStorageID: f.ArtifactStorageID, Namespace: f.Namespace,
		CreatedAt: f.CreatedAt, UpdatedAt: f.UpdatedAt,
	})
	out.Labels = entityLabelRelationFilter(f.Labels)
	for _, m := range []struct {
		dst *[]storagenamespace.Filter
		src []*gen.AdminStorageNamespaceFilter
	}{{&out.And, f.And}, {&out.Or, f.Or}, {&out.Not, f.Not}} {
		if m.src == nil {
			continue
		}
		list := make([]storagenamespace.Filter, len(m.src))
		for i, n := range m.src {
			list[i] = adminStorageNamespaceFilter(*n)
		}
		*m.dst = list
	}
	return out
}

// storageNamespaceNodes is the batch function of the StorageNamespace loader: it reads the
// namespaces of keys in one bulk get and answers one node per key, in the order of keys. A
// namespace that is missing or unreadable is a nil node and no error.
func (r *Resolver) storageNamespaceNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	var want []entity.StorageNamespaceID
	for _, k := range keys {
		if k.isRow() {
			want = append(want, storageNamespaceID(k.First))
		}
	}
	if len(want) == 0 {
		return out, nil
	}
	res, err := r.StorageNamespaces.BulkGet(ctx, want)
	if err != nil {
		return nil, []error{err}
	}
	found := make(map[uuid.UUID]*gen.StorageNamespace, len(res.Successes))
	for _, v := range res.Successes {
		found[v.ID.UUID()] = storageNamespaceNode(v)
	}
	for i, k := range keys {
		if v, ok := found[k.First]; ok && k.isRow() {
			out[i] = v
		}
	}
	return out, nil
}

// storageNamespaceLists is the loader of `ArtifactStorage.namespaces`; its arguments are the
// list input with no storages.
type storageNamespaceLists = listLoader[uuid.UUID, storagenamespace.ListInput, *gen.StorageNamespacePage]

// storageNamespacesRead reads the namespaces under the artifact storages of parents with one
// list, one page for each storage.
func (r *Resolver) storageNamespacesRead(ctx context.Context, parents []uuid.UUID, args storagenamespace.ListInput) (listPages[uuid.UUID, *gen.StorageNamespacePage], error) {
	args.Storages = artifactStorageIDs(parents)
	lists, err := r.StorageNamespaces.ListUnderStorages(ctx, args)
	if err != nil {
		return listPages[uuid.UUID, *gen.StorageNamespacePage]{}, err
	}
	out := listPages[uuid.UUID, *gen.StorageNamespacePage]{Pages: make(map[uuid.UUID]*gen.StorageNamespacePage, len(lists))}
	for _, l := range lists {
		out.Pages[l.StorageID.UUID()] = storageNamespacePage(l.Page)
	}
	return out, nil
}

// storageNamespacesUnder returns the page of the namespaces under one artifact storage,
// through the loader of the request.
func (r *Resolver) storageNamespacesUnder(ctx context.Context, parent uuid.UUID, filter *gen.StorageNamespaceFilter, orderBy []*gen.StorageNamespaceOrderBy, limit, offset *int) (*gen.StorageNamespacePage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := storagenamespace.ListInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = plainStorageNamespaceFilter(*filter)
	}
	if orderBy != nil {
		in.Order = storageNamespaceOrders(orderBy)
	}
	name, err := argsName(struct {
		Filter  *gen.StorageNamespaceFilter
		OrderBy []*gen.StorageNamespaceOrderBy
		Limit   *int
		Offset  *int
		Skip    query.Skip
	}{filter, orderBy, limit, offset, in.Skip})
	if err != nil {
		return nil, err
	}
	return r.loadersOf(ctx).storageNamespaces.load(ctx, parent, name, in)
}
