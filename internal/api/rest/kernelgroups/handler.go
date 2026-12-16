package kernelgroupsrest

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/kernelgroupapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/kernelgroups/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/kernelgroup"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag. Each search reads the
// rows under a kernel group under the READ of its session.
type Handler struct {
	ops kernelgroupapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. It is the line the routes of
// the manager app add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops kernelgroupapi.Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

func groupID(id uuid.UUID) entity.KernelGroupID { return entity.NewFieldID[entity.KernelGroupKind](id) }

// SearchKernelGroupEnvironsOfKernelGroup reads one page of the environment variables of a kernel group.
func (h *Handler) SearchKernelGroupEnvironsOfKernelGroup(ctx context.Context, req gen.SearchKernelGroupEnvironsOfKernelGroupRequestObject) (gen.SearchKernelGroupEnvironsOfKernelGroupResponseObject, error) {
	var in kernelgroup.EnvironSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if f := b.Filter; f != nil {
			in.Filter = kernelgroup.EnvironFilter{ID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), Key: restfilter.String((*restfilter.StringInput)(f.Key))}
		}
		if b.OrderBy != nil {
			for _, k := range *b.OrderBy {
				d, err := restfilter.Direction(kernelgroupapi.InvalidFilter, *k.Key)
				if err != nil {
					return nil, err
				}
				in.Order = append(in.Order, query.Order[kernelgroup.EnvironOrderField]{Field: kernelgroup.EnvironOrderKey, Direction: d})
			}
		}
	}
	res, err := h.ops.SearchEnvirons(ctx, groupID(req.KernelGroupId), in)
	if err != nil {
		return nil, err
	}
	out := gen.KernelGroupEnvironPage{Items: make([]gen.KernelGroupEnviron, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, gen.KernelGroupEnviron{Id: v.ID, KernelGroupId: v.KernelGroupID.UUID(), Key: v.Key, Value: v.Value})
	}
	return gen.SearchKernelGroupEnvironsOfKernelGroup200JSONResponse(out), nil
}

// SearchKernelGroupResourceSlotsOfKernelGroup reads one page of the resource slots of a kernel group.
func (h *Handler) SearchKernelGroupResourceSlotsOfKernelGroup(ctx context.Context, req gen.SearchKernelGroupResourceSlotsOfKernelGroupRequestObject) (gen.SearchKernelGroupResourceSlotsOfKernelGroupResponseObject, error) {
	var in kernelgroup.ResourceSlotSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if f := b.Filter; f != nil {
			in.Filter = kernelgroup.ResourceSlotFilter{
				ID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), SlotName: restfilter.String((*restfilter.StringInput)(f.SlotName)),
				Quantity: restfilter.Decimal((*restfilter.DecimalInput)(f.Quantity)),
			}
		}
		if b.OrderBy != nil {
			for _, k := range *b.OrderBy {
				for _, e := range []struct {
					field kernelgroup.ResourceSlotOrderField
					dir   *gen.OrderDirection
				}{{kernelgroup.ResourceSlotOrderSlotName, k.SlotName}, {kernelgroup.ResourceSlotOrderQuantity, k.Quantity}} {
					if e.dir == nil {
						continue
					}
					d, err := restfilter.Direction(kernelgroupapi.InvalidFilter, *e.dir)
					if err != nil {
						return nil, err
					}
					in.Order = append(in.Order, query.Order[kernelgroup.ResourceSlotOrderField]{Field: e.field, Direction: d})
				}
			}
		}
	}
	res, err := h.ops.SearchResourceSlots(ctx, groupID(req.KernelGroupId), in)
	if err != nil {
		return nil, err
	}
	out := gen.KernelGroupResourceSlotPage{Items: make([]gen.KernelGroupResourceSlot, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, gen.KernelGroupResourceSlot{Id: v.ID, KernelGroupId: v.KernelGroupID.UUID(), SlotName: v.SlotName, Quantity: v.Quantity})
	}
	return gen.SearchKernelGroupResourceSlotsOfKernelGroup200JSONResponse(out), nil
}

// SearchKernelGroupVFolderMountsOfKernelGroup reads one page of the virtual folder mounts of a kernel group.
func (h *Handler) SearchKernelGroupVFolderMountsOfKernelGroup(ctx context.Context, req gen.SearchKernelGroupVFolderMountsOfKernelGroupRequestObject) (gen.SearchKernelGroupVFolderMountsOfKernelGroupResponseObject, error) {
	var in kernelgroup.VFolderMountSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if f := b.Filter; f != nil {
			in.Filter = kernelgroup.VFolderMountFilter{
				VFolderID: restfilter.UUID((*restfilter.UUIDInput)(f.VfolderId)), MountDestination: restfilter.String((*restfilter.StringInput)(f.MountDestination)),
			}
		}
	}
	res, err := h.ops.SearchVFolderMounts(ctx, groupID(req.KernelGroupId), in)
	if err != nil {
		return nil, err
	}
	out := gen.KernelGroupVFolderMountPage{Items: make([]gen.KernelGroupVFolderMount, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, gen.KernelGroupVFolderMount{
			Id: v.ID, KernelGroupId: v.KernelGroupID.UUID(), VfolderId: v.VFolderID.UUID(), Subpath: v.Subpath,
			MountDestination: v.MountDestination, MountPermission: mountPermission(v.Permission),
		})
	}
	return gen.SearchKernelGroupVFolderMountsOfKernelGroup200JSONResponse(out), nil
}

func mountPermission(p string) gen.VFolderMountPermission {
	switch p {
	case kernelgroup.PermissionReadOnly:
		return gen.ReadOnly
	case kernelgroup.PermissionReadWrite:
		return gen.ReadWrite
	}
	return gen.None
}
