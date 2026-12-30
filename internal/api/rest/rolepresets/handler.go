package rolepresetsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/permissionapi"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/rolepresets/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/rolepresetapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rolepreset"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops rolepresetapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops rolepresetapi.Ops, v *validate.Validator) {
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

// AdminCreateRolePreset creates a role preset with its permission presets.
func (h *Handler) AdminCreateRolePreset(ctx context.Context, req gen.AdminCreateRolePresetRequestObject) (gen.AdminCreateRolePresetResponseObject, error) {
	items, err := permissionItems(deref(req.Body.Permissions), errcode.Create)
	if err != nil {
		return nil, err
	}
	in := rolepreset.CreateInput{
		Name: req.Body.Name, ScopeType: entity.Type(req.Body.ScopeType), RoleNameTemplate: req.Body.RoleNameTemplate, Permissions: items,
	}
	if req.Body.AutoAssign != nil {
		in.AutoAssign = *req.Body.AutoAssign
	}
	if req.Body.AutoAssignToOwner != nil {
		in.AutoAssignToOwner = *req.Body.AutoAssignToOwner
	}
	got, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateRolePreset201JSONResponse(response(got)), nil
}

// GetRolePreset reads one role preset.
func (h *Handler) GetRolePreset(ctx context.Context, req gen.GetRolePresetRequestObject) (gen.GetRolePresetResponseObject, error) {
	got, err := h.ops.Get(ctx, presetID(req.RolePresetId))
	if err != nil {
		return nil, err
	}
	return gen.GetRolePreset200JSONResponse(response(got)), nil
}

// UpdateRolePreset changes the fields sent.
func (h *Handler) UpdateRolePreset(ctx context.Context, req gen.UpdateRolePresetRequestObject) (gen.UpdateRolePresetResponseObject, error) {
	got, err := h.ops.Update(ctx, presetID(req.RolePresetId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateRolePreset200JSONResponse(response(got)), nil
}

// DeleteRolePreset soft deletes a role preset.
func (h *Handler) DeleteRolePreset(ctx context.Context, req gen.DeleteRolePresetRequestObject) (gen.DeleteRolePresetResponseObject, error) {
	got, err := h.ops.SoftDelete(ctx, presetID(req.RolePresetId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteRolePreset200JSONResponse(response(got)), nil
}

// RestoreRolePreset restores a soft deleted role preset.
func (h *Handler) RestoreRolePreset(ctx context.Context, req gen.RestoreRolePresetRequestObject) (gen.RestoreRolePresetResponseObject, error) {
	got, err := h.ops.Restore(ctx, presetID(req.RolePresetId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreRolePreset200JSONResponse(response(got)), nil
}

// PurgeRolePreset deletes a soft deleted role preset.
func (h *Handler) PurgeRolePreset(ctx context.Context, req gen.PurgeRolePresetRequestObject) (gen.PurgeRolePresetResponseObject, error) {
	got, err := h.ops.Purge(ctx, presetID(req.RolePresetId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeRolePreset200JSONResponse(response(got)), nil
}

// PartialBulkUpdateRolePreset updates each preset of the items.
func (h *Handler) PartialBulkUpdateRolePreset(ctx context.Context, req gen.PartialBulkUpdateRolePresetRequestObject) (gen.PartialBulkUpdateRolePresetResponseObject, error) {
	items := make([]rolepreset.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = rolepreset.UpdateItem{ID: presetID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateRolePreset200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteRolePreset soft deletes each preset of the ids.
func (h *Handler) PartialBulkDeleteRolePreset(ctx context.Context, req gen.PartialBulkDeleteRolePresetRequestObject) (gen.PartialBulkDeleteRolePresetResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, presetIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteRolePreset200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreRolePreset restores each preset of the ids.
func (h *Handler) PartialBulkRestoreRolePreset(ctx context.Context, req gen.PartialBulkRestoreRolePresetRequestObject) (gen.PartialBulkRestoreRolePresetResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, presetIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreRolePreset200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeRolePreset purges each preset of the ids.
func (h *Handler) PartialBulkPurgeRolePreset(ctx context.Context, req gen.PartialBulkPurgeRolePresetRequestObject) (gen.PartialBulkPurgeRolePresetResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, presetIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeRolePreset200JSONResponse(payload(res)), nil
}

// AdminSearchRolePresets reads one page of role presets.
func (h *Handler) AdminSearchRolePresets(ctx context.Context, req gen.AdminSearchRolePresetsRequestObject) (gen.AdminSearchRolePresetsResponseObject, error) {
	var in rolepreset.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = filter(*b.Filter); err != nil {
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
	out := gen.RolePresetPage{Items: make([]gen.RolePreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		out.Items = append(out.Items, response(p))
	}
	return gen.AdminSearchRolePresets200JSONResponse(out), nil
}

// SearchRolePresetPermissions reads one page of the permission presets of a preset.
func (h *Handler) SearchRolePresetPermissions(ctx context.Context, req gen.SearchRolePresetPermissionsRequestObject) (gen.SearchRolePresetPermissionsResponseObject, error) {
	var in rolepreset.PermissionSearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = permissionFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.SearchPermissions(ctx, []entity.RolePresetID{presetID(req.RolePresetId)}, in)
	if err != nil {
		return nil, err
	}
	out := gen.RolePermissionPresetPage{Items: make([]gen.RolePermissionPreset, 0, len(res.Items)), TotalCount: res.Total}
	for _, p := range res.Items {
		item, err := permissionResponse(p)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, item)
	}
	return gen.SearchRolePresetPermissions200JSONResponse(out), nil
}

// PartialBulkAddRolePresetPermission gives permission presets to a preset.
func (h *Handler) PartialBulkAddRolePresetPermission(ctx context.Context, req gen.PartialBulkAddRolePresetPermissionRequestObject) (gen.PartialBulkAddRolePresetPermissionResponseObject, error) {
	items, err := permissionItems(req.Body.Permissions, errcode.Create)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.AddPermissions(ctx, presetID(req.Body.RolePresetId), items)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkRolePresetPermissionPayload{
		Successes: make([]gen.RolePermissionPreset, 0, len(res.Successes)), Failed: make([]gen.PartialBulkPermissionPresetFailure, 0, len(res.Failed)),
	}
	for _, p := range res.Successes {
		item, err := permissionResponse(p)
		if err != nil {
			return nil, err
		}
		out.Successes = append(out.Successes, item)
	}
	for _, f := range res.Failed {
		name, err := permissionapi.BitName(f.Bit)
		if err != nil {
			return nil, err
		}
		bit, et := gen.PermissionBit(name), f.EntityType
		out.Failed = append(out.Failed, gen.PartialBulkPermissionPresetFailure{EntityType: &et, Permission: &bit, Message: rolepresetapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkAddRolePresetPermission200JSONResponse(out), nil
}

// PartialBulkRemoveRolePresetPermission deletes permission presets by id.
func (h *Handler) PartialBulkRemoveRolePresetPermission(ctx context.Context, req gen.PartialBulkRemoveRolePresetPermissionRequestObject) (gen.PartialBulkRemoveRolePresetPermissionResponseObject, error) {
	res, err := h.ops.RemovePermissions(ctx, req.Body.PermissionPresetIds)
	if err != nil {
		return nil, err
	}
	out := gen.PartialBulkRolePresetPermissionPayload{
		Successes: make([]gen.RolePermissionPreset, 0, len(res.Successes)), Failed: make([]gen.PartialBulkPermissionPresetFailure, 0, len(res.Failed)),
	}
	for _, p := range res.Successes {
		item, err := permissionResponse(p)
		if err != nil {
			return nil, err
		}
		out.Successes = append(out.Successes, item)
	}
	for _, f := range res.Failed {
		id := f.ID
		out.Failed = append(out.Failed, gen.PartialBulkPermissionPresetFailure{PermissionPresetId: &id, Message: rolepresetapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkRemoveRolePresetPermission200JSONResponse(out), nil
}

// ReplaceRolePresetPermissions makes the permission presets of a preset equal to the list.
func (h *Handler) ReplaceRolePresetPermissions(ctx context.Context, req gen.ReplaceRolePresetPermissionsRequestObject) (gen.ReplaceRolePresetPermissionsResponseObject, error) {
	items, err := permissionItems(req.Body.Permissions, errcode.Update)
	if err != nil {
		return nil, err
	}
	got, err := h.ops.ReplacePermissions(ctx, presetID(req.Body.RolePresetId), items, req.Body.ExpectedUpdatedAt)
	if err != nil {
		return nil, err
	}
	return gen.ReplaceRolePresetPermissions200JSONResponse(response(got)), nil
}

func presetID(id openapi_types.UUID) entity.RolePresetID {
	return entity.NewID[entity.RolePresetKind](id)
}

func presetIDs(ids []openapi_types.UUID) []entity.RolePresetID {
	out := make([]entity.RolePresetID, len(ids))
	for i, id := range ids {
		out[i] = presetID(id)
	}
	return out
}

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}

func permissionItems(in []gen.RolePermissionPresetInput, op errcode.Operation) ([]rolepreset.PermissionItem, error) {
	out := make([]rolepreset.PermissionItem, len(in))
	for i, it := range in {
		bit, ok := permissionapi.ParseBit(string(it.Permission))
		if !ok {
			return nil, permissionapi.InvalidInput(op, "permission is not an operation")
		}
		out[i] = rolepreset.PermissionItem{EntityType: it.EntityType, Bit: bit}
	}
	return out, nil
}

func updateInput(b gen.UpdateRolePresetInput) rolepreset.UpdateInput {
	return rolepreset.UpdateInput{Name: b.Name, RoleNameTemplate: b.RoleNameTemplate, AutoAssign: b.AutoAssign, AutoAssignToOwner: b.AutoAssignToOwner}
}

func response(p rolepreset.RolePreset) gen.RolePreset {
	out := gen.RolePreset{
		Id: p.ID.UUID(), Name: p.Name, RoleNameTemplate: p.RoleNameTemplate, ScopeType: string(p.ScopeType),
		AutoAssign: p.AutoAssign, AutoAssignToOwner: p.AutoAssignToOwner, State: gen.RolePresetState(p.State),
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	if p.ScopeID != nil {
		id := *p.ScopeID
		out.ScopeId = &id
	}
	return out
}

func permissionResponse(p rolepreset.PermissionPreset) (gen.RolePermissionPreset, error) {
	name, err := permissionapi.BitName(p.Bit)
	if err != nil {
		return gen.RolePermissionPreset{}, err
	}
	return gen.RolePermissionPreset{
		Id: p.ID, RolePresetId: p.RolePresetID.UUID(), EntityType: p.EntityType,
		Permission: gen.PermissionBit(name), CreatedAt: p.CreatedAt,
	}, nil
}

func payload(res query.Partial[entity.RolePresetID, rolepreset.RolePreset]) gen.PartialBulkRolePresetPayload {
	out := gen.PartialBulkRolePresetPayload{Successes: make([]gen.RolePreset, 0, len(res.Successes)), Failed: make([]gen.PartialBulkFailure, 0, len(res.Failed))}
	for _, p := range res.Successes {
		out.Successes = append(out.Successes, response(p))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: rolepresetapi.FailureMessage(f.Err)})
	}
	return out
}

func orders(keys []gen.RolePresetOrderBy) ([]query.Order[rolepreset.OrderField], error) {
	out := make([]query.Order[rolepreset.OrderField], 0, len(keys))
	for _, k := range keys {
		var field rolepreset.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = rolepreset.OrderCreatedAt, *k.CreatedAt
		case k.UpdatedAt != nil:
			field, dir = rolepreset.OrderUpdatedAt, *k.UpdatedAt
		case k.Name != nil:
			field, dir = rolepreset.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(rolepresetapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[rolepreset.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}

func filter(f gen.AdminRolePresetFilter) (rolepreset.Filter, error) {
	out := rolepreset.Filter{
		EntityID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), Name: restfilter.String((*restfilter.StringInput)(f.Name)),
		ScopeType: restfilter.String((*restfilter.StringInput)(f.ScopeType)), ScopeID: restfilter.UUID((*restfilter.UUIDInput)(f.ScopeId)),
		AutoAssign: f.AutoAssign, AutoAssignToOwner: f.AutoAssignToOwner,
		CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)), UpdatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.UpdatedAt)),
		Labels: labels(f.Labels),
	}
	var err error
	if out.State, err = restfilter.EnumFilter[gen.RolePresetState, lifecycle.State](rolepresetapi.InvalidFilter, (*restfilter.EnumInput[gen.RolePresetState])(f.State)); err != nil {
		return out, err
	}
	for _, e := range []struct {
		in  *[]gen.AdminRolePresetFilter
		out *[]rolepreset.Filter
	}{{f.AND, &out.And}, {f.OR, &out.Or}, {f.NOT, &out.Not}} {
		if e.in == nil {
			continue
		}
		for _, n := range *e.in {
			c, err := filter(n)
			if err != nil {
				return out, err
			}
			*e.out = append(*e.out, c)
		}
	}
	return out, nil
}

func permissionFilter(f gen.RolePermissionPresetFilter) (rolepreset.PermissionFilter, error) {
	bit, err := bitFilter(f.Permission)
	if err != nil {
		return rolepreset.PermissionFilter{}, err
	}
	return rolepreset.PermissionFilter{
		FieldID: restfilter.UUID((*restfilter.UUIDInput)(f.Id)), PresetID: restfilter.UUID((*restfilter.UUIDInput)(f.RolePresetId)), EntityType: restfilter.String((*restfilter.StringInput)(f.EntityType)),
		Bit: bit, CreatedAt: restfilter.DateTime((*restfilter.DateTimeInput)(f.CreatedAt)),
	}, nil
}

func bitFilter(f *gen.PermissionBitEnumFilter) (*query.EnumFilter[int], error) {
	if f == nil {
		return nil, nil
	}
	one := func(v *gen.PermissionBit) (*int, error) {
		if v == nil {
			return nil, nil
		}
		b, ok := permissionapi.ParseBit(string(*v))
		if !ok {
			return nil, rolepresetapi.InvalidFilter("permission is not an operation")
		}
		i := int(b)
		return &i, nil
	}
	many := func(vs *[]gen.PermissionBit) ([]int, error) {
		if vs == nil {
			return nil, nil
		}
		out := make([]int, len(*vs))
		for i := range *vs {
			p, err := one(&(*vs)[i])
			if err != nil {
				return nil, err
			}
			out[i] = *p
		}
		return out, nil
	}
	var out query.EnumFilter[int]
	var err error
	if out.Equals, err = one(f.Equals); err != nil {
		return nil, err
	}
	if out.NotEquals, err = one(f.NotEquals); err != nil {
		return nil, err
	}
	if out.In, err = many(f.In); err != nil {
		return nil, err
	}
	if out.NotIn, err = many(f.NotIn); err != nil {
		return nil, err
	}
	return &out, nil
}

func labels(f *gen.EntityLabelRelationFilter) *query.EntityLabelRelationFilter {
	if f == nil {
		return nil
	}
	return restfilter.Labels(&restfilter.LabelRelationInput{
		Some: labelInput(f.Some), Every: labelInput(f.Every), None: labelInput(f.None), Exists: f.Exists,
	})
}

func labelInput(f *gen.EntityLabelFilter) *restfilter.LabelInput {
	if f == nil {
		return nil
	}
	return &restfilter.LabelInput{
		CreatedAt:  (*restfilter.DateTimeInput)(f.CreatedAt),
		EntityID:   (*restfilter.UUIDInput)(f.EntityId),
		EntityType: (*restfilter.StringInput)(f.EntityType),
		ID:         (*restfilter.UUIDInput)(f.Id),
		Key:        (*restfilter.StringInput)(f.Key),
		UpdatedAt:  (*restfilter.DateTimeInput)(f.UpdatedAt),
		Value:      (*restfilter.StringInput)(f.Value),
	}
}
