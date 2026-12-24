package vfoldersrest

import (
	"context"
	"net/http"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/vfolders/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/api/vfolderapi"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/vfolder"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops    vfolderapi.Ops
	tokens vfolderapi.FileTokenOps
}

// Ops are the operations the routes of the tag call: the vfolder and its file token.
type Ops struct {
	VFolders   vfolderapi.Ops
	FileTokens vfolderapi.FileTokenOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs. It is the line the routes of the manager app
// add for the tag.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops.VFolders, tokens: ops.FileTokens}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

// CreateVFolder creates a vfolder in the state creating.
func (h *Handler) CreateVFolder(ctx context.Context, req gen.CreateVFolderRequestObject) (gen.CreateVFolderResponseObject, error) {
	in, err := createInput(*req.Body, errcode.Create)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.CreateVFolder201JSONResponse(response(v)), nil
}

// PartialBulkCreateVFolder creates each vfolder of the items.
func (h *Handler) PartialBulkCreateVFolder(ctx context.Context, req gen.PartialBulkCreateVFolderRequestObject) (gen.PartialBulkCreateVFolderResponseObject, error) {
	items := make([]vfolder.CreateInput, len(req.Body.Items))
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
	out := gen.PartialBulkCreateVFolderPayload{
		Successes: make([]gen.VFolder, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkCreateFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkCreateFailure{Index: f.ID, Message: vfolderapi.FailureMessage(f.Err)})
	}
	return gen.PartialBulkCreateVFolder200JSONResponse(out), nil
}

// GetVFolder reads one vfolder.
func (h *Handler) GetVFolder(ctx context.Context, req gen.GetVFolderRequestObject) (gen.GetVFolderResponseObject, error) {
	v, err := h.ops.Get(ctx, vfolderID(req.VfolderId))
	if err != nil {
		return nil, err
	}
	return gen.GetVFolder200JSONResponse(response(v)), nil
}

// UpdateVFolder changes the fields sent.
func (h *Handler) UpdateVFolder(ctx context.Context, req gen.UpdateVFolderRequestObject) (gen.UpdateVFolderResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, vfolderID(req.VfolderId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateVFolder200JSONResponse(response(v)), nil
}

// CloneVFolder makes a personal vfolder of the caller from the vfolder.
func (h *Handler) CloneVFolder(ctx context.Context, req gen.CloneVFolderRequestObject) (gen.CloneVFolderResponseObject, error) {
	v, err := h.ops.Clone(ctx, vfolder.CloneInput{SourceID: vfolderID(req.VfolderId), Name: req.Body.Name})
	if err != nil {
		return nil, err
	}
	return gen.CloneVFolder201JSONResponse(response(v)), nil
}

// DeleteVFolder soft deletes a vfolder.
func (h *Handler) DeleteVFolder(ctx context.Context, req gen.DeleteVFolderRequestObject) (gen.DeleteVFolderResponseObject, error) {
	v, err := h.ops.SoftDelete(ctx, vfolderID(req.VfolderId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteVFolder200JSONResponse(response(v)), nil
}

// RestoreVFolder restores a soft deleted vfolder.
func (h *Handler) RestoreVFolder(ctx context.Context, req gen.RestoreVFolderRequestObject) (gen.RestoreVFolderResponseObject, error) {
	v, err := h.ops.Restore(ctx, vfolderID(req.VfolderId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreVFolder200JSONResponse(response(v)), nil
}

// PurgeVFolder requests the permanent deletion of a soft deleted vfolder.
func (h *Handler) PurgeVFolder(ctx context.Context, req gen.PurgeVFolderRequestObject) (gen.PurgeVFolderResponseObject, error) {
	var opts vfolder.PurgeOptions
	if b := req.Body; b != nil {
		opts = purgeOptions(b.CascadeModelCard, b.Force)
	}
	v, err := h.ops.Purge(ctx, vfolderID(req.VfolderId), opts)
	if err != nil {
		return nil, err
	}
	return gen.PurgeVFolder202JSONResponse(response(v)), nil
}

// IssueVFolderFileToken signs a token for the files of a vfolder.
func (h *Handler) IssueVFolderFileToken(ctx context.Context, req gen.IssueVFolderFileTokenRequestObject) (gen.IssueVFolderFileTokenResponseObject, error) {
	t, err := h.tokens.Issue(ctx, vfolderID(req.VfolderId), vfolder.FileTokenInput{Operations: req.Body.Operations, PathPrefix: req.Body.PathPrefix})
	if err != nil {
		return nil, err
	}
	return gen.IssueVFolderFileToken200JSONResponse{Token: t.Token, Url: t.URL, ExpiresAt: t.ExpiresAt}, nil
}

// PartialBulkUpdateVFolder updates each vfolder of the items.
func (h *Handler) PartialBulkUpdateVFolder(ctx context.Context, req gen.PartialBulkUpdateVFolderRequestObject) (gen.PartialBulkUpdateVFolderResponseObject, error) {
	items := make([]vfolder.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = vfolder.UpdateItem{ID: vfolderID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateVFolder200JSONResponse(payload(res)), nil
}

// PartialBulkDeleteVFolder soft deletes each vfolder of the ids.
func (h *Handler) PartialBulkDeleteVFolder(ctx context.Context, req gen.PartialBulkDeleteVFolderRequestObject) (gen.PartialBulkDeleteVFolderResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, vfolderIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteVFolder200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreVFolder restores each vfolder of the ids.
func (h *Handler) PartialBulkRestoreVFolder(ctx context.Context, req gen.PartialBulkRestoreVFolderRequestObject) (gen.PartialBulkRestoreVFolderResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, vfolderIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreVFolder200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeVFolder requests the purge of each vfolder of the ids.
func (h *Handler) PartialBulkPurgeVFolder(ctx context.Context, req gen.PartialBulkPurgeVFolderRequestObject) (gen.PartialBulkPurgeVFolderResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, vfolderIDs(req.Body.Ids), purgeOptions(req.Body.CascadeModelCard, req.Body.Force))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeVFolder202JSONResponse(payload(res)), nil
}

// UpdateVFolderMountPolicy sets the mount permission of one user on a vfolder.
func (h *Handler) UpdateVFolderMountPolicy(ctx context.Context, req gen.UpdateVFolderMountPolicyRequestObject) (gen.UpdateVFolderMountPolicyResponseObject, error) {
	perm, err := permissionOf(req.Body.Permission, errcode.Update)
	if err != nil {
		return nil, err
	}
	p, err := h.ops.PutMountPolicy(ctx, vfolder.MountPolicyInput{
		VFolderID: vfolderID(req.VfolderId), UserID: entity.NewID[entity.UserKind](req.UserId), Permission: perm,
	})
	if err != nil {
		return nil, err
	}
	return gen.UpdateVFolderMountPolicy200JSONResponse(policyResponse(p)), nil
}

// PurgeVFolderMountPolicy removes the mount policy of one user on a vfolder.
func (h *Handler) PurgeVFolderMountPolicy(ctx context.Context, req gen.PurgeVFolderMountPolicyRequestObject) (gen.PurgeVFolderMountPolicyResponseObject, error) {
	p, err := h.ops.PurgeMountPolicy(ctx, vfolderID(req.VfolderId), entity.NewID[entity.UserKind](req.UserId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeVFolderMountPolicy200JSONResponse(policyResponse(p)), nil
}

// AdminSearchVFolders reads one page of vfolders.
func (h *Handler) AdminSearchVFolders(ctx context.Context, req gen.AdminSearchVFoldersRequestObject) (gen.AdminSearchVFoldersResponseObject, error) {
	var in vfolder.SearchInput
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
	return gen.AdminSearchVFolders200JSONResponse(pageOf(res)), nil
}

// ScopedSearchVFolders reads one page of the vfolders of the scope.
func (h *Handler) ScopedSearchVFolders(ctx context.Context, req gen.ScopedSearchVFoldersRequestObject) (gen.ScopedSearchVFoldersResponseObject, error) {
	b := req.Body
	in, err := scopedInput(b.Limit, b.Offset, b.Filter, b.OrderBy)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.ScopedSearch(ctx, scopeOf(*b.Scope), in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchVFolders200JSONResponse(pageOf(res)), nil
}

// MySearchVFolders reads one page of the vfolders of the caller.
func (h *Handler) MySearchVFolders(ctx context.Context, req gen.MySearchVFoldersRequestObject) (gen.MySearchVFoldersResponseObject, error) {
	b := req.Body
	in, err := scopedInput(b.Limit, b.Offset, b.Filter, b.OrderBy)
	if err != nil {
		return nil, err
	}
	res, err := h.ops.MySearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.MySearchVFolders200JSONResponse(pageOf(res)), nil
}

func scopedInput(limit, offset *int, filter *gen.ScopedVFolderFilter, order *[]gen.VFolderOrderBy) (vfolder.SearchInput, error) {
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return vfolder.SearchInput{}, err
	}
	in := vfolder.SearchInput{Page: page}
	if filter != nil {
		if in.Filter, err = scopedFilter(*filter); err != nil {
			return in, err
		}
	}
	if order != nil {
		in.Order, err = orders(*order)
	}
	return in, err
}

func scopeOf(s gen.VFolderScope) vfolder.Scope {
	var out vfolder.Scope
	if s.DomainIds != nil {
		for _, id := range *s.DomainIds {
			out.Domains = append(out.Domains, entity.NewID[entity.DomainKind](id))
		}
	}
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
	return out
}

func vfolderID(id openapi_types.UUID) entity.VFolderID {
	return entity.NewID[entity.VFolderKind](id)
}

func vfolderIDs(ids []openapi_types.UUID) []entity.VFolderID {
	out := make([]entity.VFolderID, len(ids))
	for i, id := range ids {
		out[i] = vfolderID(id)
	}
	return out
}

func optUUID[K entity.Kind](id *entity.ID[K]) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	v := id.UUID()
	return &v
}

func purgeOptions(cascade, force *bool) vfolder.PurgeOptions {
	return vfolder.PurgeOptions{CascadeModelCard: cascade != nil && *cascade, Force: force != nil && *force}
}

func permissionOf(p gen.VFolderMountPermission, op errcode.Operation) (vfolder.MountPermission, error) {
	v, ok := vfolder.MountPermissionOf(string(p))
	if !ok {
		return "", vfolderapi.InvalidInput(op, "the permission is none, read_only or read_write")
	}
	return v, nil
}

// createInput converts a create body.
func createInput(b gen.CreateVFolderInput, op errcode.Operation) (vfolder.CreateInput, error) {
	in := vfolder.CreateInput{Name: b.Name, Cloneable: b.Cloneable}
	if b.ProjectId != nil {
		id := entity.NewID[entity.ProjectKind](*b.ProjectId)
		in.ProjectID = &id
	}
	if b.StorageVolumeId != nil {
		id := entity.NewID[entity.StorageVolumeKind](*b.StorageVolumeId)
		in.StorageVolumeID = &id
	}
	if b.UsageMode != nil {
		u := vfolder.UsageMode(*b.UsageMode)
		in.UsageMode = &u
	}
	if b.DefaultMountPermission != nil {
		perm, err := permissionOf(*b.DefaultMountPermission, op)
		if err != nil {
			return in, err
		}
		in.DefaultMountPermission = &perm
	}
	return in, nil
}

// updateInput converts an update body: a field left out is omitted.
func updateInput(b gen.UpdateVFolderInput) (vfolder.UpdateInput, error) {
	var in vfolder.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.Cloneable != nil {
		in.Cloneable = patch.Set(*b.Cloneable)
	}
	if b.DefaultMountPermission != nil {
		perm, err := permissionOf(*b.DefaultMountPermission, errcode.Update)
		if err != nil {
			return in, err
		}
		in.DefaultMountPermission = patch.Set(perm)
	}
	return in, nil
}

func response(v vfolder.VFolder) gen.VFolder {
	out := gen.VFolder{
		Id:                     v.ID.UUID(),
		Name:                   v.Name,
		UsageMode:              gen.VFolderUsageMode(v.UsageMode),
		Cloneable:              v.Cloneable,
		DefaultMountPermission: gen.VFolderMountPermission(v.DefaultMountPermission.Name()),
		MountPermission:        gen.VFolderMountPermission(v.MountPermission.Name()),
		ProjectId:              v.ProjectID.UUID(),
		CreatorId:              optUUID(v.CreatorID),
		StorageVolumeId:        optUUID(v.StorageVolumeID),
		UnmanagedPath:          v.UnmanagedPath,
		QuotaScopeId:           v.QuotaScopeID,
		State:                  gen.VFolderState(v.State),
		Permissions:            permissionBits(v.Permissions),
		CreatedAt:              v.CreatedAt,
		UpdatedAt:              v.UpdatedAt,
		DeletedAt:              v.DeletedAt,
		OwnerUserEmail:         v.OwnerUserEmail,
		OwnerProjectName:       v.OwnerProjectName,
	}
	if v.OwnerProjectType != nil {
		t := gen.ProjectType(strings.ReplaceAll(*v.OwnerProjectType, "-", "_"))
		out.OwnerProjectType = &t
	}
	if u := v.QuotaScopeUsage; u != nil {
		out.QuotaScopeUsage = &gen.VFolderQuotaScopeUsage{UsedBytes: u.UsedBytes, ComputedAt: u.ComputedAt}
	}
	if v.DesiredState != "" {
		d := gen.VFolderDesiredState(v.DesiredState)
		out.DesiredState = &d
	}
	return out
}

func permissionBits(p rbac.Permission) []gen.PermissionBit {
	out := []gen.PermissionBit{}
	for _, b := range []struct {
		bit  rbac.Permission
		name gen.PermissionBit
	}{
		{rbac.PermissionRead, gen.Read}, {rbac.PermissionUpdate, gen.Update}, {rbac.PermissionCreate, gen.Create},
		{rbac.PermissionSoftDelete, gen.SoftDelete}, {rbac.PermissionHardDelete, gen.HardDelete},
	} {
		if p.Covers(b.bit) {
			out = append(out, b.name)
		}
	}
	return out
}

func policyResponse(p vfolder.MountPolicy) gen.VFolderMountPolicy {
	return gen.VFolderMountPolicy{
		VfolderId:  p.VFolderID.UUID(),
		UserId:     p.UserID.UUID(),
		Permission: gen.VFolderMountPermission(p.Permission.Name()),
		CreatedAt:  p.CreatedAt,
		UpdatedAt:  p.UpdatedAt,
	}
}

func pageOf(res query.Result[vfolder.VFolder]) gen.VFolderPage {
	out := gen.VFolderPage{Items: make([]gen.VFolder, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.VFolderID, vfolder.VFolder]) gen.PartialBulkVFolderPayload {
	out := gen.PartialBulkVFolderPayload{
		Successes: make([]gen.VFolder, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: vfolderapi.FailureMessage(f.Err)})
	}
	return out
}
