package vfolderautomountsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/vfolderautomounts/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/api/vfolderautomountapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/vfolderautomount"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops vfolderautomountapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops vfolderautomountapi.Ops, v *validate.Validator) {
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

// CreateVFolderAutoMount creates an auto mount in a project or of a user.
func (h *Handler) CreateVFolderAutoMount(ctx context.Context, req gen.CreateVFolderAutoMountRequestObject) (gen.CreateVFolderAutoMountResponseObject, error) {
	in, err := createInput(*req.Body, errcode.Create)
	if err != nil {
		return nil, err
	}
	m, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateVFolderAutoMount201JSONResponse(response(m)), nil
}

// PartialBulkCreateVFolderAutoMount creates each auto mount of the items.
func (h *Handler) PartialBulkCreateVFolderAutoMount(ctx context.Context, req gen.PartialBulkCreateVFolderAutoMountRequestObject) (gen.PartialBulkCreateVFolderAutoMountResponseObject, error) {
	items := make([]vfolderautomount.CreateInput, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := createInput(it, errcode.Create)
		if err != nil {
			return nil, err
		}
		items[i] = in
	}
	res, err := h.ops.PartialBulkCreate(ctx, items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkCreateVFolderAutoMountPayload{
		Successes: make([]gen.VFolderAutoMount, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkCreateFailure, 0, len(res.Failed)),
	}
	for _, m := range res.Successes {
		out.Successes = append(out.Successes, response(m))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkCreateFailure{Index: f.ID, Message: vfolderautomountapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkCreateVFolderAutoMount200JSONResponse(out), nil
}

// GetVFolderAutoMount reads one auto mount.
func (h *Handler) GetVFolderAutoMount(ctx context.Context, req gen.GetVFolderAutoMountRequestObject) (gen.GetVFolderAutoMountResponseObject, error) {
	m, err := h.ops.Get(ctx, autoMountID(req.VfolderAutoMountId))
	if err != nil {
		return nil, err
	}
	return gen.GetVFolderAutoMount200JSONResponse(response(m)), nil
}

// UpdateVFolderAutoMount changes the fields sent.
func (h *Handler) UpdateVFolderAutoMount(ctx context.Context, req gen.UpdateVFolderAutoMountRequestObject) (gen.UpdateVFolderAutoMountResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	m, err := h.ops.Update(ctx, autoMountID(req.VfolderAutoMountId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateVFolderAutoMount200JSONResponse(response(m)), nil
}

// DeleteVFolderAutoMount soft deletes an auto mount.
func (h *Handler) DeleteVFolderAutoMount(ctx context.Context, req gen.DeleteVFolderAutoMountRequestObject) (gen.DeleteVFolderAutoMountResponseObject, error) {
	m, err := h.ops.SoftDelete(ctx, autoMountID(req.VfolderAutoMountId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteVFolderAutoMount200JSONResponse(response(m)), nil
}

// RestoreVFolderAutoMount restores a soft deleted auto mount.
func (h *Handler) RestoreVFolderAutoMount(ctx context.Context, req gen.RestoreVFolderAutoMountRequestObject) (gen.RestoreVFolderAutoMountResponseObject, error) {
	m, err := h.ops.Restore(ctx, autoMountID(req.VfolderAutoMountId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreVFolderAutoMount200JSONResponse(response(m)), nil
}

// PurgeVFolderAutoMount deletes a soft deleted auto mount for good.
func (h *Handler) PurgeVFolderAutoMount(ctx context.Context, req gen.PurgeVFolderAutoMountRequestObject) (gen.PurgeVFolderAutoMountResponseObject, error) {
	m, err := h.ops.Purge(ctx, autoMountID(req.VfolderAutoMountId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeVFolderAutoMount200JSONResponse(response(m)), nil
}

// PartialBulkUpdateVFolderAutoMount updates each auto mount of the items.
func (h *Handler) PartialBulkUpdateVFolderAutoMount(ctx context.Context, req gen.PartialBulkUpdateVFolderAutoMountRequestObject) (gen.PartialBulkUpdateVFolderAutoMountResponseObject, error) {
	items := make([]vfolderautomount.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = vfolderautomount.UpdateItem{ID: autoMountID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateVFolderAutoMount200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteVFolderAutoMount soft deletes each auto mount of the ids.
func (h *Handler) PartialBulkDeleteVFolderAutoMount(ctx context.Context, req gen.PartialBulkDeleteVFolderAutoMountRequestObject) (gen.PartialBulkDeleteVFolderAutoMountResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, autoMountIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteVFolderAutoMount200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreVFolderAutoMount restores each auto mount of the ids.
func (h *Handler) PartialBulkRestoreVFolderAutoMount(ctx context.Context, req gen.PartialBulkRestoreVFolderAutoMountRequestObject) (gen.PartialBulkRestoreVFolderAutoMountResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, autoMountIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreVFolderAutoMount200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeVFolderAutoMount purges each auto mount of the ids.
func (h *Handler) PartialBulkPurgeVFolderAutoMount(ctx context.Context, req gen.PartialBulkPurgeVFolderAutoMountRequestObject) (gen.PartialBulkPurgeVFolderAutoMountResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, autoMountIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeVFolderAutoMount200JSONResponse(payload(res)), nil
}

// AdminSearchVFolderAutoMounts reads one page of auto mounts.
func (h *Handler) AdminSearchVFolderAutoMounts(ctx context.Context, req gen.AdminSearchVFolderAutoMountsRequestObject) (gen.AdminSearchVFolderAutoMountsResponseObject, error) {
	var in vfolderautomount.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchVFolderAutoMounts200JSONResponse(pageOf(res)), nil
}

// ScopedSearchVFolderAutoMounts reads one page of the auto mounts of the scope.
func (h *Handler) ScopedSearchVFolderAutoMounts(ctx context.Context, req gen.ScopedSearchVFolderAutoMountsRequestObject) (gen.ScopedSearchVFolderAutoMountsResponseObject, error) {
	b := req.Body
	page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
	if err != nil {
		return nil, err
	}
	in := vfolderautomount.SearchInput{Page: page}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	if b.OrderBy != nil {
		if in.Order, err = orders(*b.OrderBy); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopeOf(*b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchVFolderAutoMounts200JSONResponse(pageOf(res)), nil
}

func scopeOf(s gen.VFolderAutoMountScope) vfolderautomount.Scope {
	var out vfolderautomount.Scope
	if s.ProjectIds != nil {
		for _, id := range *s.ProjectIds {
			out.Projects = append(out.Projects, entity.NewID[entity.ProjectKind](id))
		}
	}
	if s.UserIds != nil {
		for _, id := range *s.UserIds {
			out.Users = append(out.Users, entity.NewID[entity.UserKind](id))
		}
	}
	if s.VfolderIds != nil {
		for _, id := range *s.VfolderIds {
			out.VFolders = append(out.VFolders, entity.NewID[entity.VFolderKind](id))
		}
	}
	return out
}

func autoMountID(id openapi_types.UUID) entity.VFolderAutoMountID {
	return entity.NewID[entity.VFolderAutoMountKind](id)
}

func autoMountIDs(ids []openapi_types.UUID) []entity.VFolderAutoMountID {
	out := make([]entity.VFolderAutoMountID, len(ids))
	for i, id := range ids {
		out[i] = autoMountID(id)
	}
	return out
}

func optID[K entity.Kind](p *openapi_types.UUID) *entity.ID[K] {
	if p == nil {
		return nil
	}
	id := entity.NewID[K](*p)
	return &id
}

func optUUID[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func permissionOf(p gen.VFolderMountPermission, op errcode.Operation) (vfolderautomount.MountPermission, error) {
	v, ok := vfolderautomount.MountPermissionOf(string(p))
	if !ok {
		return "", vfolderautomountapi.InvalidInput(op, "mountPermission is read_only or read_write")
	}
	return v, nil
}

// createInput converts a create body.
func createInput(b gen.CreateVFolderAutoMountInput, op errcode.Operation) (vfolderautomount.CreateInput, error) {
	perm, err := permissionOf(b.MountPermission, op)
	if err != nil {
		return vfolderautomount.CreateInput{}, err
	}
	return vfolderautomount.CreateInput{
		ProjectID:        optID[entity.ProjectKind](b.ProjectId),
		UserID:           optID[entity.UserKind](b.UserId),
		VFolderID:        entity.NewID[entity.VFolderKind](b.VfolderId),
		MountDestination: b.MountDestination,
		Subpath:          b.Subpath,
		MountPermission:  perm,
	}, nil
}

// updateInput converts an update body: a field left out is omitted.
func updateInput(b gen.UpdateVFolderAutoMountInput) (vfolderautomount.UpdateInput, error) {
	var in vfolderautomount.UpdateInput
	if b.MountDestination != nil {
		in.MountDestination = patch.Set(*b.MountDestination)
	}
	if b.Subpath != nil {
		in.Subpath = patch.Set(*b.Subpath)
	}
	if b.MountPermission != nil {
		perm, err := permissionOf(*b.MountPermission, errcode.Update)
		if err != nil {
			return vfolderautomount.UpdateInput{}, err
		}
		in.MountPermission = patch.Set(perm)
	}
	return in, nil
}

func response(m vfolderautomount.AutoMount) gen.VFolderAutoMount {
	return gen.VFolderAutoMount{
		Id:               m.ID.UUID(),
		ProjectId:        optUUID(m.ProjectID),
		UserId:           optUUID(m.UserID),
		VfolderId:        m.VFolderID.UUID(),
		MountDestination: m.MountDestination,
		Subpath:          m.Subpath,
		MountPermission:  gen.VFolderMountPermission(m.MountPermission.Name()),
		State:            gen.VFolderAutoMountState(m.State),
		CreatedAt:        m.CreatedAt,
		UpdatedAt:        m.UpdatedAt,
		DeletedAt:        m.DeletedAt,
	}
}

func pageOf(res query.Result[vfolderautomount.AutoMount]) gen.VFolderAutoMountPage {
	out := gen.VFolderAutoMountPage{Items: make([]gen.VFolderAutoMount, 0, len(res.Items)), TotalCount: res.Total}
	for _, m := range res.Items {
		out.Items = append(out.Items, response(m))
	}
	return out
}

func payload(res query.Partial[entity.VFolderAutoMountID, vfolderautomount.AutoMount]) gen.PartialBulkVFolderAutoMountPayload {
	out := gen.PartialBulkVFolderAutoMountPayload{
		Successes: make([]gen.VFolderAutoMount, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, m := range res.Successes {
		out.Successes = append(out.Successes, response(m))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: vfolderautomountapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.VFolderAutoMountOrderBy) ([]query.Order[vfolderautomount.OrderField], error) {
	out := make([]query.Order[vfolderautomount.OrderField], 0, len(keys))
	for _, k := range keys {
		var field vfolderautomount.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = vfolderautomount.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = vfolderautomount.OrderUpdatedAt, *k.UpdatedAt
		case k.DeletedAt != nil:
			field, dir = vfolderautomount.OrderDeletedAt, *k.DeletedAt
		case k.MountDestination != nil:
			field, dir = vfolderautomount.OrderMountDestination, *k.MountDestination
		default:
			continue
		}
		d, err := restfilter.Direction(vfolderautomountapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[vfolderautomount.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func adminFilter(f gen.AdminVFolderAutoMountFilter) (vfolderautomount.Filter, error) {
	out, err := baseFilter(gen.VFolderAutoMountFilter{
		CreatedAt: f.CreatedAt, DeletedAt: f.DeletedAt, Id: f.Id, MountDestination: f.MountDestination,
		MountPermission: f.MountPermission, ProjectId: f.ProjectId, State: f.State, UpdatedAt: f.UpdatedAt,
		UserId: f.UserId, VfolderId: f.VfolderId,
	})
	if err != nil {
		return out, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nestedAdmin(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedAdmin(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedAdmin(f.NOT)
	return out, err
}

func nestedAdmin(list *[]gen.AdminVFolderAutoMountFilter) ([]vfolderautomount.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]vfolderautomount.Filter, len(*list))
	for i, f := range *list {
		c, err := adminFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

func scopedFilter(f gen.ScopedVFolderAutoMountFilter) (vfolderautomount.Filter, error) {
	out, err := baseFilter(gen.VFolderAutoMountFilter{
		CreatedAt: f.CreatedAt, DeletedAt: f.DeletedAt, Id: f.Id, MountDestination: f.MountDestination,
		MountPermission: f.MountPermission, ProjectId: f.ProjectId, State: f.State, UpdatedAt: f.UpdatedAt,
		UserId: f.UserId, VfolderId: f.VfolderId,
	})
	if err != nil {
		return out, err
	}
	if f.Labels != nil {
		out.Labels = restfilter.Labels(labelRelationInput(*f.Labels))
	}
	if out.And, err = nestedScoped(f.AND); err != nil {
		return out, err
	}
	if out.Or, err = nestedScoped(f.OR); err != nil {
		return out, err
	}
	out.Not, err = nestedScoped(f.NOT)
	return out, err
}

func nestedScoped(list *[]gen.ScopedVFolderAutoMountFilter) ([]vfolderautomount.Filter, error) {
	if list == nil {
		return nil, nil
	}
	out := make([]vfolderautomount.Filter, len(*list))
	for i, f := range *list {
		c, err := scopedFilter(f)
		if err != nil {
			return nil, err
		}
		out[i] = c
	}
	return out, nil
}

// baseFilter converts the fields of the entity. The permission names of the enum are the
// names of the REST enum: read_only and read_write.
func baseFilter(f gen.VFolderAutoMountFilter) (vfolderautomount.Filter, error) {
	var out vfolderautomount.Filter
	var err error
	out.EntityID, out.ProjectID = restfilter.UUID((*restfilter.UUIDInput)(f.Id)), restfilter.UUID((*restfilter.UUIDInput)(f.ProjectId))
	out.UserID, out.VFolderID = restfilter.UUID((*restfilter.UUIDInput)(f.UserId)), restfilter.UUID((*restfilter.UUIDInput)(f.VfolderId))
	out.MountDestination = restfilter.String((*restfilter.StringInput)(f.MountDestination))
	if out.MountPermission, err = restfilter.EnumFilter[gen.VFolderMountPermission, vfolderautomount.MountPermission](vfolderautomountapi.InvalidFilter, (*restfilter.EnumInput[gen.VFolderMountPermission])(f.MountPermission)); err != nil {
		return out, err
	}
	if err := permissionNames(out.MountPermission); err != nil {
		return out, err
	}
	if out.State, err = restfilter.EnumFilter[gen.VFolderAutoMountState, lifecycle.State](vfolderautomountapi.InvalidFilter, (*restfilter.EnumInput[gen.VFolderAutoMountState])(f.State)); err != nil {
		return out, err
	}
	out.CreatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt))
	out.UpdatedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt))
	out.DeletedAt = restfilter.DateTime((*restfilter.DateTimeInput)(f.DeletedAt))
	return out, nil
}

// permissionNames changes the read_only and read_write of the enum filter to the ro and rw of
// vfolderautomount.MountPermission. The filter holds the enum names until here.
func permissionNames(f *query.EnumFilter[vfolderautomount.MountPermission]) error {
	if f == nil {
		return nil
	}
	conv := func(p vfolderautomount.MountPermission) (vfolderautomount.MountPermission, error) {
		v, ok := vfolderautomount.MountPermissionOf(string(p))
		if !ok {
			return "", vfolderautomountapi.InvalidFilter("mountPermission is read_only or read_write")
		}
		return v, nil
	}
	var err error
	one := func(p **vfolderautomount.MountPermission) {
		if err != nil || *p == nil {
			return
		}
		var v vfolderautomount.MountPermission
		if v, err = conv(**p); err == nil {
			*p = &v
		}
	}
	one(&f.Equals)
	one(&f.NotEquals)
	for _, list := range [][]vfolderautomount.MountPermission{f.In, f.NotIn} {
		for i := range list {
			if err == nil {
				list[i], err = conv(list[i])
			}
		}
	}
	return err
}
