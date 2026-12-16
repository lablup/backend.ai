package resolver

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/registryapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

// containerRegistryNamespaceScanTypeName is the GraphQL type name of a scan, the type name of
// its Relay id.
const containerRegistryNamespaceScanTypeName = "ContainerRegistryNamespaceScan"

// containerRegistryNamespaceScanResolvers is the part of the Resolver the
// ContainerRegistryNamespaceScan resolvers read: its Ops field and its node loader.
type containerRegistryNamespaceScanResolvers struct {
	// ContainerRegistryNamespaceScans runs the operations of the scan.
	ContainerRegistryNamespaceScans registryapi.ScanOps
}

// UseContainerRegistryNamespaceScans sets the operations of the scan.
func (r *Resolver) UseContainerRegistryNamespaceScans(ops registryapi.ScanOps) {
	r.ContainerRegistryNamespaceScans = ops
}

func (*containerRegistryNamespaceScanResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[containerRegistryNamespaceScanTypeName] = dataloadgen.NewLoader(r.containerRegistryNamespaceScanNodes, opts...)
}

func scanID(id uuid.UUID) entity.ContainerRegistryNamespaceScanID {
	return entity.NewFieldID[entity.ContainerRegistryNamespaceScanKind](id)
}

func containerRegistryNamespaceScanNode(v registrynamespace.Scan) *gen.ContainerRegistryNamespaceScan {
	out := &gen.ContainerRegistryNamespaceScan{
		ID:           compat.EncodeRelayID(containerRegistryNamespaceScanTypeName, v.ID.UUID()),
		FieldID:      v.ID.UUID(),
		NamespaceID:  v.NamespaceID.UUID(),
		Reference:    v.Reference,
		ScannedCount: v.ScannedCount,
		SkippedCount: v.SkippedCount,
		FailedCount:  v.FailedCount,
		State:        gen.ContainerRegistryNamespaceScanState(strings.ToUpper(string(v.State))),
		CreatedAt:    v.CreatedAt,
		UpdatedAt:    v.UpdatedAt,
	}
	if v.DesiredState != registrynamespace.ScanNoRequest {
		d := gen.ContainerRegistryNamespaceScanDesiredState(strings.ToUpper(string(v.DesiredState)))
		out.DesiredState = &d
	}
	return out
}

// containerRegistryNamespaceScanNodes is the batch function of the scan loader. A scan that is
// missing or unreadable is a nil node and no error.
func (r *Resolver) containerRegistryNamespaceScanNodes(ctx context.Context, keys []nodeKey) ([]gen.Node, []error) {
	out := make([]gen.Node, len(keys))
	if r.ContainerRegistryNamespaceScans == nil {
		return out, nil
	}
	for i, k := range keys {
		if !k.isRow() {
			continue
		}
		v, err := r.ContainerRegistryNamespaceScans.Get(ctx, scanID(k.First))
		if err != nil {
			if kind, ok := errcode.KindOf(err); ok && (kind == errcode.NotFound || kind == errcode.Forbidden) {
				continue
			}
			return nil, []error{err}
		}
		out[i] = containerRegistryNamespaceScanNode(v)
	}
	return out, nil
}

// namespaceScanList reads the scans under one namespace, as one list of one parent.
func (r *Resolver) namespaceScanList(ctx context.Context, namespace uuid.UUID, limit, offset *int) (*gen.ContainerRegistryNamespaceScanPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	res, err := r.ContainerRegistryNamespaceScans.ListByNamespace(ctx, registrynamespace.ScanListInput{
		Namespaces: []entity.ContainerRegistryNamespaceID{containerRegistryNamespaceID(namespace)}, Page: page, Skip: pageSkip(ctx),
	})
	if err != nil {
		return nil, err
	}
	if len(res.Failed) > 0 {
		return nil, res.Failed[0].Err
	}
	out := &gen.ContainerRegistryNamespaceScanPage{Items: []*gen.ContainerRegistryNamespaceScan{}}
	if len(res.Successes) == 0 {
		return out, nil
	}
	list := res.Successes[0].Page
	out.TotalCount = list.Total
	for _, v := range list.Items {
		out.Items = append(out.Items, containerRegistryNamespaceScanNode(v))
	}
	return out, nil
}
