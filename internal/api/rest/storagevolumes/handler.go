package storagevolumesrest

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/storagevolumes/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storagevolumeapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storagevolume"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops storagevolumeapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops storagevolumeapi.Ops, v *validate.Validator) {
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

// GetStorageVolume reads one storage volume.
func (h *Handler) GetStorageVolume(ctx context.Context, req gen.GetStorageVolumeRequestObject) (gen.GetStorageVolumeResponseObject, error) {
	v, err := h.ops.Get(ctx, volumeID(req.StorageVolumeId))
	if err != nil {
		return nil, err
	}
	return gen.GetStorageVolume200JSONResponse(response(v)), nil
}

// UpdateStorageVolume changes the fields sent.
func (h *Handler) UpdateStorageVolume(ctx context.Context, req gen.UpdateStorageVolumeRequestObject) (gen.UpdateStorageVolumeResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, volumeID(req.StorageVolumeId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateStorageVolume200JSONResponse(response(v)), nil
}

// PartialBulkUpdateStorageVolume updates each volume of the items.
func (h *Handler) PartialBulkUpdateStorageVolume(ctx context.Context, req gen.PartialBulkUpdateStorageVolumeRequestObject) (gen.PartialBulkUpdateStorageVolumeResponseObject, error) {
	items := make([]storagevolume.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = storagevolume.UpdateItem{ID: volumeID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateStorageVolume200JSONResponse(payload(res)), nil
}

// DeleteStorageVolume soft deletes a storage volume.
func (h *Handler) DeleteStorageVolume(ctx context.Context, req gen.DeleteStorageVolumeRequestObject) (gen.DeleteStorageVolumeResponseObject, error) {
	v, err := h.ops.SoftDelete(ctx, volumeID(req.StorageVolumeId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteStorageVolume200JSONResponse(response(v)), nil
}

// RestoreStorageVolume restores a soft deleted storage volume.
func (h *Handler) RestoreStorageVolume(ctx context.Context, req gen.RestoreStorageVolumeRequestObject) (gen.RestoreStorageVolumeResponseObject, error) {
	v, err := h.ops.Restore(ctx, volumeID(req.StorageVolumeId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreStorageVolume200JSONResponse(response(v)), nil
}

// PartialBulkDeleteStorageVolume soft deletes each volume of the ids.
func (h *Handler) PartialBulkDeleteStorageVolume(ctx context.Context, req gen.PartialBulkDeleteStorageVolumeRequestObject) (gen.PartialBulkDeleteStorageVolumeResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, volumeIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteStorageVolume200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreStorageVolume restores each volume of the ids.
func (h *Handler) PartialBulkRestoreStorageVolume(ctx context.Context, req gen.PartialBulkRestoreStorageVolumeRequestObject) (gen.PartialBulkRestoreStorageVolumeResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, volumeIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreStorageVolume200JSONResponse(payload(res)), nil
}

// AdminSearchStorageVolumes reads one page of storage volumes. A search that names no state
// returns the ready volumes.
func (h *Handler) AdminSearchStorageVolumes(ctx context.Context, req gen.AdminSearchStorageVolumesRequestObject) (gen.AdminSearchStorageVolumesResponseObject, error) {
	var in storagevolume.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = globalFilter(*b.Filter); err != nil {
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
	out := gen.StorageVolumePage{Items: make([]gen.StorageVolume, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchStorageVolumes200JSONResponse(out), nil
}

// GetMyStorageVolumePermissions lists the volumes the caller has permissions on.
func (h *Handler) GetMyStorageVolumePermissions(ctx context.Context, _ gen.GetMyStorageVolumePermissionsRequestObject) (gen.GetMyStorageVolumePermissionsResponseObject, error) {
	list, err := h.ops.MyPermissions(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.MyStorageVolumePermissionList{Items: make([]gen.MyStorageVolumePermission, 0, len(list))}
	for _, m := range list {
		perms := make([]gen.StorageVolumePermission, len(m.Permissions))
		for i, p := range m.Permissions {
			perms[i] = gen.StorageVolumePermission(p.Name())
		}
		out.Items = append(out.Items, gen.MyStorageVolumePermission{
			StorageVolumeId: m.VolumeID.UUID(),
			Name:            m.Name,
			Permissions:     perms,
		})
	}
	return gen.GetMyStorageVolumePermissions200JSONResponse(out), nil
}

func volumeID(id openapi_types.UUID) entity.StorageVolumeID {
	return entity.NewID[entity.StorageVolumeKind](id)
}

func volumeIDs(ids []openapi_types.UUID) []entity.StorageVolumeID {
	out := make([]entity.StorageVolumeID, len(ids))
	for i, id := range ids {
		out[i] = volumeID(id)
	}
	return out
}

// updateInput converts an update body: a field left out is omitted, and a storage group sent
// as null is detached.
func updateInput(b gen.UpdateStorageVolumeInput) (storagevolume.UpdateInput, error) {
	var in storagevolume.UpdateInput
	if b.StatusStaleAfterSeconds != nil {
		in.StatusStaleAfterSeconds = patch.Set(*b.StatusStaleAfterSeconds)
	}
	if b.UsageExposure != nil {
		fields := make([]storagevolume.UsageField, len(*b.UsageExposure))
		for i, f := range *b.UsageExposure {
			fields[i] = storagevolume.UsageField(f)
		}
		in.UsageExposure = patch.Set(fields)
	}
	switch {
	case b.StorageGroupId.IsNull():
		in.StorageGroupID = patch.Null[entity.StorageGroupID]()
	case b.StorageGroupId.IsSet():
		s, _ := b.StorageGroupId.Get()
		id, err := uuid.Parse(s)
		if err != nil {
			return in, errcode.NewEntity(storagevolume.Type(), errcode.Update, errcode.InvalidInput).WithMsg("storage_group_id is not a UUID")
		}
		in.StorageGroupID = patch.Set(entity.NewID[entity.StorageGroupKind](id))
	}
	return in, nil
}

func response(v storagevolume.Volume) gen.StorageVolume {
	exposure := make([]gen.StorageVolumeUsageField, len(v.UsageExposure))
	for i, f := range v.UsageExposure {
		exposure[i] = gen.StorageVolumeUsageField(f)
	}
	out := gen.StorageVolume{
		Id:                      v.ID.UUID(),
		Name:                    v.Name,
		State:                   gen.StorageVolumeState(v.State),
		StatusStaleAfterSeconds: int(v.StatusStaleAfter.Seconds()),
		UsageExposure:           exposure,
		DeletedAt:               v.DeletedAt,
		CreatedAt:               v.CreatedAt,
		UpdatedAt:               v.UpdatedAt,
	}
	if v.StorageBackendID != nil {
		id := v.StorageBackendID.UUID()
		out.StorageBackendId = &id
	}
	if v.StorageGroupID != nil {
		id := v.StorageGroupID.UUID()
		out.StorageGroupId = &id
	}
	return out
}

func payload(res query.Partial[entity.StorageVolumeID, storagevolume.Volume]) gen.PartialBulkStorageVolumePayload {
	out := gen.PartialBulkStorageVolumePayload{
		Successes: make([]gen.StorageVolume, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: storagevolumeapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.StorageVolumeOrderBy) ([]query.Order[storagevolume.OrderField], error) {
	out := make([]query.Order[storagevolume.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field storagevolume.OrderField
			dir   *gen.OrderDirection
		}{
			{storagevolume.OrderCreatedAt, k.CreatedAt}, {storagevolume.OrderUpdatedAt, k.UpdatedAt},
			{storagevolume.OrderName, k.Name}, {storagevolume.OrderDeletedAt, k.DeletedAt},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(storagevolumeapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[storagevolume.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
