package artifactregistriesrest

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/artifactregistries/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifactregistry"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops artifactapi.RegistryOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops artifactapi.RegistryOps, v *validate.Validator) {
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

// AdminCreateArtifactRegistry creates an artifact registry.
func (h *Handler) AdminCreateArtifactRegistry(ctx context.Context, req gen.AdminCreateArtifactRegistryRequestObject) (gen.AdminCreateArtifactRegistryResponseObject, error) {
	b := req.Body
	settings, err := settingsOf(errcode.Create, b.Settings)
	if err != nil {
		return nil, err
	}
	in := artifactregistry.CreateInput{Name: b.Name, Type: b.Type, URL: b.Url, Settings: settings}
	if b.CredentialId != nil {
		id := entity.NewID[entity.CredentialKind](*b.CredentialId)
		in.CredentialID = &id
	}
	v, err := h.ops.Create(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.AdminCreateArtifactRegistry201JSONResponse(response(v)), nil
}

// GetArtifactRegistry reads one artifact registry.
func (h *Handler) GetArtifactRegistry(ctx context.Context, req gen.GetArtifactRegistryRequestObject) (gen.GetArtifactRegistryResponseObject, error) {
	v, err := h.ops.Get(ctx, registryID(req.ArtifactRegistryId))
	if err != nil {
		return nil, err
	}
	return gen.GetArtifactRegistry200JSONResponse(response(v)), nil
}

// UpdateArtifactRegistry changes the fields sent.
func (h *Handler) UpdateArtifactRegistry(ctx context.Context, req gen.UpdateArtifactRegistryRequestObject) (gen.UpdateArtifactRegistryResponseObject, error) {
	in, err := updateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	v, err := h.ops.Update(ctx, registryID(req.ArtifactRegistryId), in)
	if err != nil {
		return nil, err
	}
	return gen.UpdateArtifactRegistry200JSONResponse(response(v)), nil
}

// PartialBulkUpdateArtifactRegistry updates each registry of the items.
func (h *Handler) PartialBulkUpdateArtifactRegistry(ctx context.Context, req gen.PartialBulkUpdateArtifactRegistryRequestObject) (gen.PartialBulkUpdateArtifactRegistryResponseObject, error) {
	items := make([]artifactregistry.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		in, err := updateInput(*it.Input)
		if err != nil {
			return nil, err
		}
		items[i] = artifactregistry.UpdateItem{ID: registryID(it.Id), Input: in}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateArtifactRegistry200JSONResponse(payload(res)), nil
}

// PurgeArtifactRegistry deletes an artifact registry in the request.
func (h *Handler) PurgeArtifactRegistry(ctx context.Context, req gen.PurgeArtifactRegistryRequestObject) (gen.PurgeArtifactRegistryResponseObject, error) {
	v, err := h.ops.Purge(ctx, registryID(req.ArtifactRegistryId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeArtifactRegistry200JSONResponse(response(v)), nil
}

// PartialBulkPurgeArtifactRegistry purges each registry of the ids.
func (h *Handler) PartialBulkPurgeArtifactRegistry(ctx context.Context, req gen.PartialBulkPurgeArtifactRegistryRequestObject) (gen.PartialBulkPurgeArtifactRegistryResponseObject, error) {
	ids := make([]entity.ArtifactRegistryID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = registryID(id)
	}
	res, err := h.ops.PartialBulkPurge(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeArtifactRegistry200JSONResponse(payload(res)), nil
}

// AdminSearchArtifactRegistries reads one page of artifact registries.
func (h *Handler) AdminSearchArtifactRegistries(ctx context.Context, req gen.AdminSearchArtifactRegistriesRequestObject) (gen.AdminSearchArtifactRegistriesResponseObject, error) {
	var in artifactregistry.SearchInput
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
	out := gen.ArtifactRegistryPage{Items: make([]gen.ArtifactRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchArtifactRegistries200JSONResponse(out), nil
}

// SearchReadableArtifactRegistries reads one page of the artifact registries the caller may read.
func (h *Handler) SearchReadableArtifactRegistries(ctx context.Context, req gen.SearchReadableArtifactRegistriesRequestObject) (gen.SearchReadableArtifactRegistriesResponseObject, error) {
	var in artifactregistry.SearchInput
	if b := req.Body; b != nil {
		page, err := pageinput.Args{Limit: b.Limit, Offset: b.Offset}.Page()
		if err != nil {
			return nil, err
		}
		in.Page = page
		if b.Filter != nil {
			if in.Filter, err = readableFilter(*b.Filter); err != nil {
				return nil, err
			}
		}
		if b.OrderBy != nil {
			if in.Order, err = orders(*b.OrderBy); err != nil {
				return nil, err
			}
		}
	}
	res, err := h.ops.SearchReadable(ctx, in)
	if err != nil {
		return nil, err
	}
	out := gen.ArtifactRegistryPage{Items: make([]gen.ArtifactRegistry, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.SearchReadableArtifactRegistries200JSONResponse(out), nil
}

// ListArtifactRegistryTypes lists the entity extensions of the artifact registry.
func (h *Handler) ListArtifactRegistryTypes(ctx context.Context, _ gen.ListArtifactRegistryTypesRequestObject) (gen.ListArtifactRegistryTypesResponseObject, error) {
	types, err := h.ops.Types(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.ArtifactRegistryTypeList{Items: make([]gen.ArtifactRegistryType, 0, len(types))}
	for _, t := range types {
		keys := make([]string, 0, len(t.Description.QueryKeys))
		for _, k := range t.Description.QueryKeys {
			keys = append(keys, k.Name)
		}
		creds := t.CredentialTypes
		if creds == nil {
			creds = []string{}
		}
		out.Items = append(out.Items, gen.ArtifactRegistryType{
			Name: string(t.Description.Name), Enabled: t.Description.Enabled, CredentialTypes: creds, QueryKeys: keys,
			SettingsSchema: t.Description.SettingsSchema,
		})
	}
	return gen.ListArtifactRegistryTypes200JSONResponse(out), nil
}

// ScanArtifactRegistry requests a scan of an artifact registry.
func (h *Handler) ScanArtifactRegistry(ctx context.Context, req gen.ScanArtifactRegistryRequestObject) (gen.ScanArtifactRegistryResponseObject, error) {
	in := artifactregistry.ScanInput{RegistryID: registryID(req.ArtifactRegistryId)}
	if b := req.Body; b != nil {
		in.Options = scanOptions(*b)
	}
	v, err := h.ops.RequestScan(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.ScanArtifactRegistry202JSONResponse(scanResponse(v)), nil
}

// ImportArtifactModel requests the import of one model of an artifact registry.
func (h *Handler) ImportArtifactModel(ctx context.Context, req gen.ImportArtifactModelRequestObject) (gen.ImportArtifactModelResponseObject, error) {
	b := req.Body
	in := artifactregistry.ImportModelInput{RegistryID: registryID(req.ArtifactRegistryId), ModelID: b.ModelId, Revision: b.Revision}
	if b.CredentialId != nil {
		id := entity.NewID[entity.CredentialKind](*b.CredentialId)
		in.CredentialID = &id
	}
	if b.TargetVfolderId != nil {
		id := entity.NewID[entity.VFolderKind](*b.TargetVfolderId)
		in.TargetVFolderID = &id
	}
	v, err := h.ops.ImportModel(ctx, in)
	if err != nil {
		return nil, err
	}
	return gen.ImportArtifactModel202JSONResponse(scanResponse(v)), nil
}

// GetArtifactRegistryScan reads one scan.
func (h *Handler) GetArtifactRegistryScan(ctx context.Context, req gen.GetArtifactRegistryScanRequestObject) (gen.GetArtifactRegistryScanResponseObject, error) {
	v, err := h.ops.GetScan(ctx, entity.NewFieldID[entity.ArtifactRegistryScanKind](req.ScanId))
	if err != nil {
		return nil, err
	}
	return gen.GetArtifactRegistryScan200JSONResponse(scanResponse(v)), nil
}

func registryID(id openapi_types.UUID) entity.ArtifactRegistryID {
	return entity.NewID[entity.ArtifactRegistryKind](id)
}

// settingsOf converts the settings of a body. A body with none has `{}`.
func settingsOf(op errcode.Operation, v *gen.JSON) (entityext.Settings, error) {
	if v == nil {
		return entityext.Settings{}, nil
	}
	raw, err := json.Marshal(*v)
	if err != nil {
		return entityext.Settings{}, artifactapi.RegistryInvalidInput(op, "settings is not valid JSON")
	}
	s, err := entityext.NewSettings(raw)
	if err != nil {
		return entityext.Settings{}, errcode.NewEntity(artifactregistry.Type(), op, errcode.InvalidInput).WithMsg("settings is not a JSON object").Wrap(err)
	}
	return s, nil
}

// updateInput converts an update body: a field left out is omitted, and a null credential_id
// removes the credential.
func updateInput(b gen.UpdateArtifactRegistryInput) (artifactregistry.UpdateInput, error) {
	var in artifactregistry.UpdateInput
	if b.Name != nil {
		in.Name = patch.Set(*b.Name)
	}
	if b.Url != nil {
		in.URL = patch.Set(*b.Url)
	}
	if b.Settings != nil {
		s, err := settingsOf(errcode.Update, b.Settings)
		if err != nil {
			return in, err
		}
		in.Settings = patch.Set(s)
	}
	switch {
	case b.CredentialId.IsNull():
		in.CredentialID = patch.Null[entity.CredentialID]()
	case b.CredentialId.IsSet():
		raw, _ := b.CredentialId.Get()
		id, err := uuid.Parse(raw)
		if err != nil {
			return in, artifactapi.RegistryInvalidInput(errcode.Update, "credential_id is not a UUID")
		}
		in.CredentialID = patch.Set(entity.NewID[entity.CredentialKind](id))
	}
	return in, nil
}

func scanOptions(b gen.ScanArtifactRegistryInput) artifactregistry.ScanOptions {
	var o artifactregistry.ScanOptions
	if b.ArtifactType != nil {
		v := string(*b.ArtifactType)
		o.ArtifactType = &v
	}
	if b.SortKey != nil {
		v := string(*b.SortKey)
		o.SortKey = &v
	}
	o.Limit, o.Search = b.Limit, b.Search
	if b.Models != nil {
		o.Models = make([]artifactregistry.ScanModel, len(*b.Models))
		for i, m := range *b.Models {
			o.Models[i] = artifactregistry.ScanModel{ModelID: m.ModelId, Revision: m.Revision}
		}
	}
	return o
}

func response(v artifactregistry.Registry) gen.ArtifactRegistry {
	out := gen.ArtifactRegistry{
		Id: v.ID.UUID(), Name: v.Name, Type: v.Type, Url: v.URL, Settings: v.Settings.JSON(),
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.CredentialID != nil {
		id := v.CredentialID.UUID()
		out.CredentialId = &id
	}
	return out
}

func scanResponse(v artifactregistry.Scan) gen.ArtifactRegistryScan {
	out := gen.ArtifactRegistryScan{
		Id: v.ID.UUID(), ArtifactRegistryId: v.RegistryID.UUID(), State: gen.ArtifactRegistryScanState(v.State),
		Limit: v.Options.Limit, Search: v.Options.Search, Models: make([]gen.ArtifactScanModel, len(v.Options.Models)),
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.Options.ArtifactType != nil {
		t := gen.ArtifactType(*v.Options.ArtifactType)
		out.ArtifactType = &t
	}
	if v.Options.SortKey != nil {
		k := gen.ArtifactScanSortKey(*v.Options.SortKey)
		out.SortKey = &k
	}
	if v.DesiredState != artifactregistry.ScanNoRequest {
		d := gen.ArtifactRegistryScanDesiredState(v.DesiredState)
		out.DesiredState = &d
	}
	for i, m := range v.Options.Models {
		out.Models[i] = gen.ArtifactScanModel{ModelId: m.ModelID, Revision: m.Revision}
	}
	if v.ArtifactRevisionID != nil {
		id := v.ArtifactRevisionID.UUID()
		out.ArtifactRevisionId = &id
	}
	return out
}

func payload(res query.Partial[entity.ArtifactRegistryID, artifactregistry.Registry]) gen.PartialBulkArtifactRegistryPayload {
	out := gen.PartialBulkArtifactRegistryPayload{
		Successes: make([]gen.ArtifactRegistry, 0, len(res.Successes)),
		Failed:    make([]gen.PartialBulkFailure, 0, len(res.Failed)),
	}
	for _, v := range res.Successes {
		out.Successes = append(out.Successes, response(v))
	}
	for _, f := range res.Failed {
		out.Failed = append(out.Failed, gen.PartialBulkFailure{Id: f.ID.UUID(), Message: artifactapi.FailureMessage(f.Err)})
	}
	return out
}

// orders converts the order keys. The request validation guarantees one property per key.
func orders(keys []gen.ArtifactRegistryOrderBy) ([]query.Order[artifactregistry.OrderField], error) {
	out := make([]query.Order[artifactregistry.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifactregistry.OrderField
			dir   *gen.OrderDirection
		}{
			{artifactregistry.OrderCreatedAt, k.CreatedAt}, {artifactregistry.OrderUpdatedAt, k.UpdatedAt},
			{artifactregistry.OrderName, k.Name}, {artifactregistry.OrderType, k.Type},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(artifactapi.RegistryInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[artifactregistry.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
