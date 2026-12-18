package artifactstoragesrest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/artifactstorageapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/artifactstorages/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifactstorage"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops artifactstorageapi.Ops
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops artifactstorageapi.Ops, v *validate.Validator) {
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

// AdminCreateArtifactStorage creates an artifact storage.
func (h *Handler) AdminCreateArtifactStorage(ctx context.Context, req gen.AdminCreateArtifactStorageRequestObject) (gen.AdminCreateArtifactStorageResponseObject, error) {
	b := req.Body
	settings, err := settingsOf(errcode.Create, b.Settings)
	if err != nil {
		return nil, err
	}
	in := artifactstorage.CreateInput{Name: b.Name, Type: b.Type, Settings: settings, StorageProxyName: b.StorageProxyName}
	if b.IsDefault != nil {
		in.IsDefault = *b.IsDefault
	}
	if b.CredentialId != nil {
		id := entity.NewID[entity.CredentialKind](*b.CredentialId)
		in.CredentialID = &id
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateArtifactStorage201JSONResponse(response(v)), nil
}

// GetArtifactStorage reads one artifact storage.
func (h *Handler) GetArtifactStorage(ctx context.Context, req gen.GetArtifactStorageRequestObject) (gen.GetArtifactStorageResponseObject, error) {
	v, err := h.ops.Get(ctx, storageID(req.ArtifactStorageId))
	if err != nil {
		return nil, err
	}
	return gen.GetArtifactStorage200JSONResponse(response(v)), nil
}

// UpdateArtifactStorage changes the fields sent.
func (h *Handler) UpdateArtifactStorage(ctx context.Context, req gen.UpdateArtifactStorageRequestObject) (gen.UpdateArtifactStorageResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, storageID(req.ArtifactStorageId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateArtifactStorage200JSONResponse(response(v)), nil
}

// PartialBulkUpdateArtifactStorage updates each storage of the items.
func (h *Handler) PartialBulkUpdateArtifactStorage(ctx context.Context, req gen.PartialBulkUpdateArtifactStorageRequestObject) (gen.PartialBulkUpdateArtifactStorageResponseObject, error) {
	items := make([]artifactstorage.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = artifactstorage.UpdateItem{ID: storageID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateArtifactStorage200JSONResponse(payload(res)), nil
}

// PurgeArtifactStorage deletes a storage in the request. A storage with namespaces is a
// conflict.
func (h *Handler) PurgeArtifactStorage(ctx context.Context, req gen.PurgeArtifactStorageRequestObject) (gen.PurgeArtifactStorageResponseObject, error) {
	v, err := h.ops.Purge(ctx, storageID(req.ArtifactStorageId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeArtifactStorage200JSONResponse(response(v)), nil
}

// PartialBulkPurgeArtifactStorage purges each storage of the ids.
func (h *Handler) PartialBulkPurgeArtifactStorage(ctx context.Context, req gen.PartialBulkPurgeArtifactStorageRequestObject) (gen.PartialBulkPurgeArtifactStorageResponseObject, error) {
	ids := make([]entity.ArtifactStorageID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = storageID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeArtifactStorage200JSONResponse(payload(res)), nil
}

// AdminSearchArtifactStorages reads one page of artifact storages.
func (h *Handler) AdminSearchArtifactStorages(ctx context.Context, req gen.AdminSearchArtifactStoragesRequestObject) (gen.AdminSearchArtifactStoragesResponseObject, error) {
	var in artifactstorage.SearchInput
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
	out := gen.ArtifactStoragePage{Items: make([]gen.ArtifactStorage, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchArtifactStorages200JSONResponse(out), nil
}

// ListArtifactStorageTypes lists the entity extensions of the artifact storage.
func (h *Handler) ListArtifactStorageTypes(ctx context.Context, _ gen.ListArtifactStorageTypesRequestObject) (gen.ListArtifactStorageTypesResponseObject, error) {
	types, err := h.ops.Types(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.ArtifactStorageTypeList{Items: make([]gen.ArtifactStorageType, 0, len(types))}
	for _, t := range types {
		keys := make([]string, len(t.QueryKeys))
		for i, k := range t.QueryKeys {
			keys[i] = k.Name
		}
		out.Items = append(out.Items, gen.ArtifactStorageType{
			Name:            string(t.Name),
			Enabled:         t.Enabled,
			SettingsSchema:  t.SettingsSchema,
			CredentialTypes: t.CredentialTypes,
			QueryKeys:       keys,
		})
	}
	return gen.ListArtifactStorageTypes200JSONResponse(out), nil
}

func storageID(id openapi_types.UUID) entity.ArtifactStorageID {
	return entity.NewID[entity.ArtifactStorageKind](id)
}

// settingsOf converts the settings of a body to JSON.
func settingsOf(op errcode.Operation, v gen.JSON) (json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, artifactstorageapi.InvalidInput(op, "settings is not valid JSON")
	}
	return raw, nil
}

// updateInput converts an update body: a field left out is omitted, and a credential sent as
// null is detached.
func updateInput(b gen.UpdateArtifactStorageInput) (artifactstorage.UpdateInput, error) {
	var in artifactstorage.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.StorageProxyName != nil {
		in.StorageProxyName = patch.Set(*b.StorageProxyName)
	}
	if b.IsDefault != nil {
		in.IsDefault = patch.Set(*b.IsDefault)
	}
	if b.Settings != nil {
		raw, err := settingsOf(errcode.Update, *b.Settings)
		if err != nil {
			return in, err
		}
		in.Settings = patch.Set(raw)
	}
	switch {
	case b.CredentialId.IsNull():
		in.CredentialID = patch.Null[entity.CredentialID]()
	case b.CredentialId.IsSet():
		s, _ := b.CredentialId.Get()
		id, err := uuid.Parse(s)
		if err != nil {
			return in, artifactstorageapi.InvalidInput(errcode.Update, "credential_id is not a UUID")
		}
		in.CredentialID = patch.Set(entity.NewID[entity.CredentialKind](id))
	}
	return in, nil
}

func response(v artifactstorage.Storage) gen.ArtifactStorage {
	out := gen.ArtifactStorage{
		Id:               v.ID.UUID(),
		Name:             v.Name,
		Type:             v.Type,
		Settings:         v.Settings.JSON(),
		StorageProxyName: v.StorageProxyName,
		IsDefault:        v.IsDefault,
		CreatedAt:        v.CreatedAt,
		UpdatedAt:        v.UpdatedAt,
	}
	if v.CredentialID != nil {
		id := v.CredentialID.UUID()
		out.CredentialId = &id
	}
	return out
}

func payload(res query.Partial[entity.ArtifactStorageID, artifactstorage.Storage]) gen.PartialBulkArtifactStoragePayload {
	out := gen.PartialBulkArtifactStoragePayload{
		Successes: make([]gen.ArtifactStorage, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: artifactstorageapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.ArtifactStorageOrderBy) ([]query.Order[artifactstorage.OrderField], error) {
	out := make([]query.Order[artifactstorage.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifactstorage.OrderField
			dir   *gen.OrderDirection
		}{
			{artifactstorage.OrderCreatedAt, k.CreatedAt}, {artifactstorage.OrderUpdatedAt, k.UpdatedAt},
			{artifactstorage.OrderName, k.Name}, {artifactstorage.OrderType, k.Type},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(artifactstorageapi.InvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[artifactstorage.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
