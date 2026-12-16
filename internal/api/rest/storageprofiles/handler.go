package storageprofilesrest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/storageprofiles/gen"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/storageprofileapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/storageprofile"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops storageprofileapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops storageprofileapi.Ops, v *validate.Validator) {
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

// AdminCreateStorageProfile creates a storage profily.
func (h *Handler) AdminCreateStorageProfile(ctx context.Context, req gen.AdminCreateStorageProfileRequestObject) (gen.AdminCreateStorageProfileResponseObject, error) {
	b := req.Body
	in := storageprofile.CreateInput{Name: b.Name}
	if b.DefaultStorageVolumeId != nil {
		id := entity.NewID[entity.StorageVolumeKind](*b.DefaultStorageVolumeId)
		in.DefaultStorageVolumeID = &id
	}
	if b.DefaultMountPermission != nil {
		m, err := storageprofileapi.ParseMount(errcode.Create, string(*b.DefaultMountPermission))
		if err != nil {
			return nil, err
		}
		in.DefaultMountPermission = &m
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateStorageProfile201JSONResponse(response(v)), nil
}

// GetStorageProfile reads one storage profily.
func (h *Handler) GetStorageProfile(ctx context.Context, req gen.GetStorageProfileRequestObject) (gen.GetStorageProfileResponseObject, error) {
	v, err := h.ops.Get(ctx, profileID(req.StorageProfileId))
	if err != nil {
		return nil, err
	}
	return gen.GetStorageProfile200JSONResponse(response(v)), nil
}

// AdminSearchStorageProfiles reads one page of storage profilies.
func (h *Handler) AdminSearchStorageProfiles(ctx context.Context, req gen.AdminSearchStorageProfilesRequestObject) (gen.AdminSearchStorageProfilesResponseObject, error) {
	var in storageprofile.SearchInput
	if b := req.Body; b != nil {
		var err error
		if in, err = searchInput(b.Limit, b.Offset, b.OrderBy); err != nil {
			return nil, err
		}
		if b.Filter != nil {
			if in.Filter, err = adminFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.GlobalSearch(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminSearchStorageProfiles200JSONResponse(pageOf(res)), nil
}

// ScopedSearchStorageProfiles reads one page of the storage profilies the named users, projects
// and domains use.
func (h *Handler) ScopedSearchStorageProfiles(ctx context.Context, req gen.ScopedSearchStorageProfilesRequestObject) (gen.ScopedSearchStorageProfilesResponseObject, error) {
	b := req.Body
	scopes, err := storageprofileapi.Scopes(deref(b.Scope.UserIds), deref(b.Scope.ProjectIds), deref(b.Scope.DomainIds))
	if err != nil {
		return nil, err
	}
	in, err := searchInput(b.Limit, b.Offset, b.OrderBy)
	if err != nil {
		return nil, err
	}
	if b.Filter != nil {
		if in.Filter, err = scopedFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.ScopedSearch(ctx, scopes, in)
	if err != nil {
		return nil, err
	}
	return gen.ScopedSearchStorageProfiles200JSONResponse(pageOf(res)), nil
}

// AdminAggregateStorageProfiles counts the storage profilies that match the filter.
func (h *Handler) AdminAggregateStorageProfiles(ctx context.Context, req gen.AdminAggregateStorageProfilesRequestObject) (gen.AdminAggregateStorageProfilesResponseObject, error) {
	var in storageprofile.AggregateInput
	if b := req.Body; b != nil && b.Filter != nil {
		var err error
		if in.Filter, err = adminFilter(*b.Filter); err != nil {
			return nil, err
		}
	}
	res, err := h.ops.GlobalAggregate(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminAggregateStorageProfiles200JSONResponse{Total: gen.StorageProfileAggregateValues{Count: int(res.Total.Count)}}, nil
}

// UpdateStorageProfile changes the fields sent.
func (h *Handler) UpdateStorageProfile(ctx context.Context, req gen.UpdateStorageProfileRequestObject) (gen.UpdateStorageProfileResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, profileID(req.StorageProfileId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateStorageProfile200JSONResponse(response(v)), nil
}

// PurgeStorageProfile deletes a storage profily.
func (h *Handler) PurgeStorageProfile(ctx context.Context, req gen.PurgeStorageProfileRequestObject) (gen.PurgeStorageProfileResponseObject, error) {
	v, err := h.ops.Purge(ctx, profileID(req.StorageProfileId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeStorageProfile200JSONResponse(response(v)), nil
}

// PartialBulkUpdateStorageProfile updates each storage profily of the items.
func (h *Handler) PartialBulkUpdateStorageProfile(ctx context.Context, req gen.PartialBulkUpdateStorageProfileRequestObject) (gen.PartialBulkUpdateStorageProfileResponseObject, error) {
	items := make([]storageprofile.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = storageprofile.UpdateItem{ID: profileID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateStorageProfile200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeStorageProfile deletes each storage profily of the ids.
func (h *Handler) PartialBulkPurgeStorageProfile(ctx context.Context, req gen.PartialBulkPurgeStorageProfileRequestObject) (gen.PartialBulkPurgeStorageProfileResponseObject, error) {
	ids := make([]entity.StorageProfileID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = profileID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeStorageProfile200JSONResponse(payload(res)), nil
}

func profileID(id openapi_types.UUID) entity.StorageProfileID {
	return entity.NewID[entity.StorageProfileKind](id)
}

func deref[T any](p *[]T) []T {
	if p == nil {
		return nil
	}
	return *p
}

func updateInput(b gen.UpdateStorageProfileInput) (storageprofile.UpdateInput, error) {
	var in storageprofile.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	var err error
	if in.DefaultStorageVolumeID, err = nullableID[entity.StorageVolumeKind](b.DefaultStorageVolumeId); err != nil {
		return storageprofile.UpdateInput{}, err
	}
	switch {
	case b.DefaultMountPermission.IsNull():
		in.DefaultMountPermission = patch.Null[storageprofile.MountPermission]()
	case b.DefaultMountPermission.IsSet():
		name, _ := b.DefaultMountPermission.Get()
		m, err := storageprofileapi.ParseMount(errcode.Update, name)
		if err != nil {
			return storageprofile.UpdateInput{}, err
		}
		in.DefaultMountPermission = patch.Set(m)
	}
	return in, nil
}

// nullableID converts an id sent as a string: left out is omitted, null clears it.
func nullableID[K entity.Kind](v patch.Value[string]) (patch.Value[entity.ID[K]], error) {
	switch {
	case v.IsOmitted():
		return patch.Value[entity.ID[K]]{}, nil
	case v.IsNull():
		return patch.Null[entity.ID[K]](), nil
	}
	s, _ := v.Get()
	id, err := uuid.Parse(s)
	if err != nil {
		return patch.Value[entity.ID[K]]{}, storageprofileapi.InvalidInput(errcode.Update, fmt.Sprintf("%q is not a UUID", s))
	}
	return patch.Set(entity.NewID[K](id)), nil
}

func response(v storageprofile.StorageProfile) gen.StorageProfile {
	out := gen.StorageProfile{Id: v.ID.UUID(), Name: v.Name, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt}
	if v.DefaultStorageVolumeID != nil {
		id := v.DefaultStorageVolumeID.UUID()
		out.DefaultStorageVolumeId = &id
	}
	if v.DefaultMountPermission != nil {
		m := gen.VFolderMountPermission(storageprofileapi.MountName(*v.DefaultMountPermission))
		out.DefaultMountPermission = &m
	}
	return out
}

func pageOf(res query.Result[storageprofile.StorageProfile]) gen.StorageProfilePage {
	out := gen.StorageProfilePage{Items: make([]gen.StorageProfile, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return out
}

func payload(res query.Partial[entity.StorageProfileID, storageprofile.StorageProfile]) gen.PartialBulkStorageProfilePayload {
	out := gen.PartialBulkStorageProfilePayload{
		Successes: make([]gen.StorageProfile, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: storageprofileapi.FailureMessage(f.Err)})
	}
	return out
}

// searchInput converts the page and the order of a search body. The filter is the caller's.
func searchInput(limit, offset *int, order *[]gen.StorageProfileOrderBy) (storageprofile.SearchInput, error) {
	var in storageprofile.SearchInput
	page, err := pageinput.Args{Limit: limit, Offset: offset}.Page()
	if err != nil {
		return in, err
	}
	in.Page = page
	if order != nil {
		if in.Order, err = orders(*order); err != nil {
			return in, err
		}
	}
	return in, nil
}

func orders(keys []gen.StorageProfileOrderBy) ([]query.Order[storageprofile.OrderField], error) {
	out := make([]query.Order[storageprofile.OrderField], 0, len(keys))
	for _, k := range keys {
		var field storageprofile.OrderField
		var dir gen.OrderDirection
		switch {
		case k.CreatedAt != nil:
			field, dir = storageprofile.OrderCreatedAt, *k.CreatedAt
		case k.Name != nil:
			field, dir = storageprofile.OrderName, *k.Name
		default:
			continue
		}
		d, err := restfilter.Direction(storageprofileapi.InvalidFilter, dir)
		if err != nil {
			return nil, err
		}
		out = append(out, query.Order[storageprofile.OrderField]{Field: field, Direction: d})
	}
	return out, nil
}
