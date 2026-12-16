package resolver

import (
	"context"

	"github.com/vikstrous/dataloadgen"

	"github.com/lablup/backend.ai/internal/api/compat"
	"github.com/lablup/backend.ai/internal/api/graphql/gen"
	"github.com/lablup/backend.ai/internal/api/graphql/scalar"
	"github.com/lablup/backend.ai/internal/api/kernelgroupapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// kernelGroupResolvers is the part of the Resolver the KernelGroup resolvers read: the Ops of
// the rows under a kernel group and, in addNodeLoaders, its node loaders. The kernel group
// itself is read through the session Ops.
type kernelGroupResolvers struct {
	KernelGroups kernelgroupapi.Ops
}

// UseKernelGroups sets the Ops of the rows under a kernel group.
func (r *Resolver) UseKernelGroups(ops kernelgroupapi.Ops) { r.KernelGroups = ops }

func (*kernelGroupResolvers) addNodeLoaders(r *Resolver, opts []dataloadgen.Option, nodes map[string]*nodeLoader) {
	nodes[kernelGroupTypeName] = dataloadgen.NewLoader(r.kernelGroupNodeBatch, opts...)
}

const (
	kernelGroupEnvironTypeName      = "KernelGroupEnviron"
	kernelGroupResourceSlotTypeName = "KernelGroupResourceSlot"
	kernelGroupVFolderMountTypeName = "KernelGroupVFolderMount"
)

func kernelGroupEntityID(id gen.KernelGroup) entity.KernelGroupID {
	return entity.NewFieldID[entity.KernelGroupKind](id.FieldID)
}

func (r *Resolver) kernelGroupEnvirons(ctx context.Context, obj *gen.KernelGroup, filter *gen.KernelGroupEnvironFilter, orderBy []*gen.KernelGroupEnvironOrderBy, limit, offset *int) (*gen.KernelGroupEnvironPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := kernelgroup.EnvironSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = kernelgroup.EnvironFilter{ID: uuidFilter(filter.FieldID), Key: stringFilter(filter.Key)}
	}
	if orderBy != nil {
		in.Order = make([]query.Order[kernelgroup.EnvironOrderField], 0, len(orderBy))
		for _, k := range orderBy {
			if k.Key != nil {
				in.Order = append(in.Order, query.Order[kernelgroup.EnvironOrderField]{Field: kernelgroup.EnvironOrderKey, Direction: orderDirection(*k.Key)})
			}
		}
	}
	res, err := r.KernelGroups.SearchEnvirons(ctx, kernelGroupEntityID(*obj), in)
	if err != nil {
		return nil, err
	}
	out := &gen.KernelGroupEnvironPage{Items: make([]*gen.KernelGroupEnviron, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, &gen.KernelGroupEnviron{
			ID: compat.EncodeRelayID(kernelGroupEnvironTypeName, v.ID), FieldID: v.ID, KernelGroupID: v.KernelGroupID.UUID(), Key: v.Key, Value: v.Value,
		})
	}
	return out, nil
}

func (r *Resolver) kernelGroupResourceSlots(ctx context.Context, obj *gen.KernelGroup, filter *gen.KernelGroupResourceSlotFilter, orderBy []*gen.KernelGroupResourceSlotOrderBy, limit, offset *int) (*gen.KernelGroupResourceSlotPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := kernelgroup.ResourceSlotSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = kernelgroup.ResourceSlotFilter{ID: uuidFilter(filter.FieldID), SlotName: stringFilter(filter.SlotName), Quantity: decimalFilter(filter.Quantity)}
	}
	if orderBy != nil {
		in.Order = make([]query.Order[kernelgroup.ResourceSlotOrderField], 0, len(orderBy))
		for _, k := range orderBy {
			if k.SlotName != nil {
				in.Order = append(in.Order, query.Order[kernelgroup.ResourceSlotOrderField]{Field: kernelgroup.ResourceSlotOrderSlotName, Direction: orderDirection(*k.SlotName)})
			}
			if k.Quantity != nil {
				in.Order = append(in.Order, query.Order[kernelgroup.ResourceSlotOrderField]{Field: kernelgroup.ResourceSlotOrderQuantity, Direction: orderDirection(*k.Quantity)})
			}
		}
	}
	res, err := r.KernelGroups.SearchResourceSlots(ctx, kernelGroupEntityID(*obj), in)
	if err != nil {
		return nil, err
	}
	out := &gen.KernelGroupResourceSlotPage{Items: make([]*gen.KernelGroupResourceSlot, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, &gen.KernelGroupResourceSlot{
			ID: compat.EncodeRelayID(kernelGroupResourceSlotTypeName, v.ID), FieldID: v.ID, KernelGroupID: v.KernelGroupID.UUID(),
			SlotName: v.SlotName, Quantity: scalar.Decimal(v.Quantity),
		})
	}
	return out, nil
}

func (r *Resolver) kernelGroupVFolderMounts(ctx context.Context, obj *gen.KernelGroup, filter *gen.KernelGroupVFolderMountFilter, limit, offset *int) (*gen.KernelGroupVFolderMountPage, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return nil, err
	}
	in := kernelgroup.VFolderMountSearchInput{Page: page, Skip: pageSkip(ctx)}
	if filter != nil {
		in.Filter = kernelgroup.VFolderMountFilter{VFolderID: uuidFilter(filter.VfolderID), MountDestination: stringFilter(filter.MountDestination)}
	}
	res, err := r.KernelGroups.SearchVFolderMounts(ctx, kernelGroupEntityID(*obj), in)
	if err != nil {
		return nil, err
	}
	out := &gen.KernelGroupVFolderMountPage{Items: make([]*gen.KernelGroupVFolderMount, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, &gen.KernelGroupVFolderMount{
			ID: compat.EncodeRelayID(kernelGroupVFolderMountTypeName, v.ID), FieldID: v.ID, KernelGroupID: v.KernelGroupID.UUID(),
			VfolderID: v.VFolderID.UUID(), Subpath: v.Subpath, MountDestination: v.MountDestination,
			MountPermission: mountPermissionOut(v.Permission),
		})
	}
	return out, nil
}

// mountPermissionOut maps the stored permission (`ro`, `rw`) to the GraphQL enum.
func mountPermissionOut(p string) gen.VFolderMountPermission {
	if p == kernelgroup.PermissionReadWrite {
		return gen.VFolderMountPermissionReadWrite
	}
	return gen.VFolderMountPermissionReadOnly
}
