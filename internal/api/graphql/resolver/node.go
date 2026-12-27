package resolver

import (
	"context"
	"time"

	"github.com/99designs/gqlgen/graphql"
	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/domain/domain"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// MaxNodes is the most ids `nodes` takes (BEP-1086); it takes 1 to MaxNodes, and the `min=1,max=100` tag of the argument answers an empty list.
const MaxNodes = 100

// DefaultNodeWait is the wait of a node loader when Options.NodeWait is zero.
const DefaultNodeWait = 2 * time.Millisecond

// Options are the settings of the resolver.
type Options struct {
	// NodeWait is how long a node loader waits for more ids before it reads. Zero means 2ms.
	NodeWait time.Duration
}

// nodeKey is the id of a node a loader reads: the uuid of a row in First, or the two ends of a
// relation in First and Second.
type nodeKey struct {
	First, Second uuid.UUID
}

func (k nodeKey) isRow() bool { return k.Second == uuid.Nil }

func keyOf(id compat.NodeID) nodeKey {
	if len(id.UUIDs) == 2 {
		return nodeKey{First: id.UUIDs[0], Second: id.UUIDs[1]}
	}
	return nodeKey{First: id.UUIDs[0]}
}

// nodeLoader reads the nodes of one GraphQL type. It batches the ids asked within a wait, of
// every `node` and `nodes` field of the request, into one read that answers one node per id:
// nil for a node that is missing, unreadable or whose id has not the form of the type.
type nodeLoader = dataloadgen.Loader[nodeKey, gen.Node]

type loadersKey struct{}

// requestLoaders are the loaders of one request: the loader of each type that has a node, by
// GraphQL type name, and the loader of each to-many field under a parent.
type requestLoaders struct {
	nodes map[string]*nodeLoader
	// volumesUsable reads `VFolder.storageVolume`: a volume the acting user may use is readable.
	volumesUsable *nodeLoader
	registries    *registryListLoader
	// imageAliases and namespaceImages are the loaders of `Image.aliases` and
	// `ContainerRegistryNamespace.images`.
	imageAliases    *aliasLists
	namespaceImages *namespaceImageLists
	// storageNamespaces and storageVolumes are the loaders of `ArtifactStorage.namespaces` and
	// `StorageBackend.storageVolumes`.
	storageNamespaces *storageNamespaceLists
	storageVolumes    *storageVolumeLists
	labels            *entityLabelListLoader
	rolePermissions   *rolePermissionListLoader
	roleUsers         *roleUserListLoader
	presetPerms       *presetPermissionListLoader
	presetRoles       *presetRoleListLoader
	presets           *metricPresetListLoader
	metricPresets     *metricPresetLoader
	presetCategories  *metricPresetCategoryLoader
	sessions          *sessionLoaders
	kernelAgents      *kernelAgentLoader
	kernelDevices     *kernelDeviceLoader
	// storageAssignments are the loaders of `User.storageGroupAssignments` and
	// `Project.storageGroupAssignments`.
	storageAssignments *storageAssignmentLoaders
	// resourceAssignments are the loaders of `User.resourceGroupAssignments` and
	// `Project.resourceGroupAssignments`.
	resourceAssignments *resourceAssignmentLoaders
	resourceGroups      *resourceGroupLoaders
	artifacts           *artifactLoaders
	latest              *latestRevisions
	dataSources         *dataSourceLoaders
	// workloadRecipes reads the recipe a workload started from, by the revision of the recipe.
	workloadRecipes *workloadRecipeLoader
}

// newLoaders returns the loaders of a request. A loader caches what it read, so it lives as
// long as the request. This is the one place that maps a type to its loader: a type that
// implements Node adds one entry to nodes, whether it is an entity, a relation or a field (the
// domain here, the other entities in addNodeLoaders of their own file), and a
// to-many field under a parent adds one loader keyed by the parent and the arguments of the
// field. A type not listed resolves to null.
func (r *Resolver) newLoaders() *requestLoaders {
	wait := r.Options.NodeWait
	if wait <= 0 {
		wait = DefaultNodeWait
	}
	opts := []dataloadgen.Option{dataloadgen.WithWait(wait), dataloadgen.WithBatchCapacity(domain.MaxBulkItems)}
	nodes := map[string]*nodeLoader{
		domainTypeName:         dataloadgen.NewLoader(r.domainNodes, opts...),
		domainRegistryTypeName: dataloadgen.NewLoader(r.domainRegistryNodes, opts...),
	}
	r.addNodeLoaders(r, opts, nodes)
	return &requestLoaders{
		nodes:               nodes,
		volumesUsable:       dataloadgen.NewLoader(r.storageVolumeNodesUsable, opts...),
		registries:          newRegistryListLoader(r, opts...),
		imageAliases:        newListLoader(r.aliasListRead, opts...),
		namespaceImages:     newListLoader(r.namespaceImagesRead, opts...),
		storageNamespaces:   newListLoader(r.storageNamespacesRead, opts...),
		storageVolumes:      newListLoader(r.storageVolumesRead, opts...),
		labels:              newEntityLabelListLoader(r, opts...),
		rolePermissions:     newListLoader(r.rolePermissionLists, opts...),
		roleUsers:           newListLoader(r.roleUserLists, opts...),
		presetPerms:         newListLoader(r.presetPermissionLists, opts...),
		presetRoles:         newListLoader(r.presetRoleLists, opts...),
		presets:             newMetricPresetListLoader(r, opts...),
		metricPresets:       dataloadgen.NewLoader(r.metricPresetBatch, opts...),
		presetCategories:    dataloadgen.NewLoader(r.metricPresetCategoryBatch, opts...),
		sessions:            newSessionLoaders(r, opts...),
		kernelAgents:        dataloadgen.NewLoader(r.kernelAgentBatch, opts...),
		kernelDevices:       dataloadgen.NewLoader(r.kernelDeviceBatch, opts...),
		storageAssignments:  newStorageAssignmentLoaders(r, opts...),
		resourceAssignments: newResourceAssignmentLoaders(r, opts...),
		resourceGroups:      newResourceGroupLoaders(r, nodes[resourceGroupTypeName], opts...),
		artifacts:           newArtifactLoaders(r, opts...),
		latest:              newLatestRevisions(r, opts...),
		dataSources:         newDataSourceLoaders(r, opts...),
		workloadRecipes:     newWorkloadRecipeLoader(r, opts...),
	}
}

// operationLoaders is the extension that puts the loaders of a request in its context.
type operationLoaders struct{ r *Resolver }

func (operationLoaders) ExtensionName() string { return "NodeLoaders" }

func (operationLoaders) Validate(graphql.ExecutableSchema) error { return nil }

func (e operationLoaders) InterceptOperation(ctx context.Context, next graphql.OperationHandler) graphql.ResponseHandler {
	return next(context.WithValue(ctx, loadersKey{}, e.r.newLoaders()))
}

// loadersOf returns the loaders of the request. A context that has none (the resolver used
// without NewHandler) gets loaders of its own, so only the batching across fields is lost.
func (r *Resolver) loadersOf(ctx context.Context) *requestLoaders {
	if l, ok := ctx.Value(loadersKey{}).(*requestLoaders); ok {
		return l
	}
	return r.newLoaders()
}

// resolveNodes returns one node per id in the order of ids, through the loaders of the
// request. An id that does not decode, or more than MaxNodes ids (an empty list is rejected before, by the argument tag), is an InvalidInput error; an
// id of a type with no loader, and a node that is missing or unreadable, is nil.
func (r *Resolver) resolveNodes(ctx context.Context, ids []string) ([]gen.Node, error) {
	if len(ids) > MaxNodes {
		return nil, errcode.NewSystem(relayDomain, errcode.Read, errcode.InvalidInput).WithMsg("nodes takes at most 100 ids")
	}
	loaders := r.loadersOf(ctx).nodes
	thunks := make([]func() (gen.Node, error), len(ids))
	for i, id := range ids {
		v, err := DecodeNodeID(id)
		if err != nil {
			return nil, err
		}
		if l, ok := loaders[v.TypeName]; ok {
			thunks[i] = l.LoadThunk(ctx, keyOf(v))
		}
	}
	out := make([]gen.Node, len(ids))
	for i, thunk := range thunks {
		if thunk == nil {
			continue
		}
		n, err := thunk()
		if err != nil {
			return nil, err
		}
		out[i] = n
	}
	return out, nil
}
