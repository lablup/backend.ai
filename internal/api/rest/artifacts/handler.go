package artifactsrest

import (
	"context"
	"encoding/json"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/artifacts/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifact"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops artifactapi.ArtifactOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops artifactapi.ArtifactOps, v *validate.Validator) {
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

// GetArtifact reads one artifact, a soft deleted one too.
func (h *Handler) GetArtifact(ctx context.Context, req gen.GetArtifactRequestObject) (gen.GetArtifactResponseObject, error) {
	v, err := h.ops.Get(ctx, artifactID(req.ArtifactId))
	if err != nil {
		return nil, err
	}
	return gen.GetArtifact200JSONResponse(response(v)), nil
}

// UpdateArtifact changes the fields sent.
func (h *Handler) UpdateArtifact(ctx context.Context, req gen.UpdateArtifactRequestObject) (gen.UpdateArtifactResponseObject, error) {
	v, err := h.ops.Update(ctx, artifactID(req.ArtifactId), updateInput(*req.Body))
	if err != nil {
		return nil, err
	}
	return gen.UpdateArtifact200JSONResponse(response(v)), nil
}

// PartialBulkUpdateArtifact updates each artifact of the items.
func (h *Handler) PartialBulkUpdateArtifact(ctx context.Context, req gen.PartialBulkUpdateArtifactRequestObject) (gen.PartialBulkUpdateArtifactResponseObject, error) {
	items := make([]artifact.UpdateItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = artifact.UpdateItem{ID: artifactID(it.Id), Input: updateInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkUpdate(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkUpdateArtifact200JSONResponse(payload(res)), nil
}

// DeleteArtifact soft deletes an artifact.
func (h *Handler) DeleteArtifact(ctx context.Context, req gen.DeleteArtifactRequestObject) (gen.DeleteArtifactResponseObject, error) {
	v, err := h.ops.SoftDelete(ctx, artifactID(req.ArtifactId))
	if err != nil {
		return nil, err
	}
	return gen.DeleteArtifact200JSONResponse(response(v)), nil
}

// RestoreArtifact restores a soft deleted artifact.
func (h *Handler) RestoreArtifact(ctx context.Context, req gen.RestoreArtifactRequestObject) (gen.RestoreArtifactResponseObject, error) {
	v, err := h.ops.Restore(ctx, artifactID(req.ArtifactId))
	if err != nil {
		return nil, err
	}
	return gen.RestoreArtifact200JSONResponse(response(v)), nil
}

// PurgeArtifact deletes a soft deleted artifact in the request.
func (h *Handler) PurgeArtifact(ctx context.Context, req gen.PurgeArtifactRequestObject) (gen.PurgeArtifactResponseObject, error) {
	v, err := h.ops.Purge(ctx, artifactID(req.ArtifactId))
	if err != nil {
		return nil, err
	}
	return gen.PurgeArtifact200JSONResponse(response(v)), nil
}

// PartialBulkDeleteArtifact soft deletes each artifact of the ids.
func (h *Handler) PartialBulkDeleteArtifact(ctx context.Context, req gen.PartialBulkDeleteArtifactRequestObject) (gen.PartialBulkDeleteArtifactResponseObject, error) {
	res, err := h.ops.PartialBulkSoftDelete(ctx, artifactIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkDeleteArtifact200JSONResponse(payload(res)), nil
}

// PartialBulkRestoreArtifact restores each artifact of the ids.
func (h *Handler) PartialBulkRestoreArtifact(ctx context.Context, req gen.PartialBulkRestoreArtifactRequestObject) (gen.PartialBulkRestoreArtifactResponseObject, error) {
	res, err := h.ops.PartialBulkRestore(ctx, artifactIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkRestoreArtifact200JSONResponse(payload(res)), nil
}

// PartialBulkPurgeArtifact purges each artifact of the ids.
func (h *Handler) PartialBulkPurgeArtifact(ctx context.Context, req gen.PartialBulkPurgeArtifactRequestObject) (gen.PartialBulkPurgeArtifactResponseObject, error) {
	res, err := h.ops.PartialBulkPurge(ctx, artifactIDs(req.Body.Ids))
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkPurgeArtifact200JSONResponse(payload(res)), nil
}

// AdminSearchArtifacts reads one page of artifacts.
func (h *Handler) AdminSearchArtifacts(ctx context.Context, req gen.AdminSearchArtifactsRequestObject) (gen.AdminSearchArtifactsResponseObject, error) {
	var in artifact.SearchInput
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
	out := gen.ArtifactPage{Items: make([]gen.Artifact, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchArtifacts200JSONResponse(out), nil
}

func artifactID(id openapi_types.UUID) entity.ArtifactID {
	return entity.NewID[entity.ArtifactKind](id)
}

func artifactIDs(ids []openapi_types.UUID) []entity.ArtifactID {
	out := make([]entity.ArtifactID, len(ids))
	for i, id := range ids {
		out[i] = artifactID(id)
	}
	return out
}

// updateInput converts an update body: a field left out is omitted, and a null description
// clears it.
func updateInput(b gen.UpdateArtifactInput) artifact.UpdateInput {
	in := artifact.UpdateInput{Description: b.Description}
	if b.Readonly != nil {
		in.Readonly = patch.Set(*b.Readonly)
	}
	return in
}

func response(v artifact.Artifact) gen.Artifact {
	out := gen.Artifact{
		Id: v.ID.UUID(), Type: gen.ArtifactType(v.Type), Name: v.Name, RegistryId: v.RegistryID.UUID(),
		SourceRegistryType: v.SourceRegistryType, SourceRegistryId: v.SourceRegistryID, Description: v.Description,
		Readonly: v.Readonly, State: gen.ArtifactState(v.State), ScannedAt: v.ScannedAt, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if len(v.Extra) > 0 {
		var extra gen.JSON
		if err := json.Unmarshal(v.Extra, &extra); err == nil {
			out.Extra = &extra
		}
	}
	return out
}

func payload(res query.Partial[entity.ArtifactID, artifact.Artifact]) gen.PartialBulkArtifactPayload {
	out := gen.PartialBulkArtifactPayload{
		Successes: make([]gen.Artifact, 0, len(res.Successes)),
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
func orders(keys []gen.ArtifactOrderBy) ([]query.Order[artifact.OrderField], error) {
	out := make([]query.Order[artifact.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifact.OrderField
			dir   *gen.OrderDirection
		}{
			{artifact.OrderCreatedAt, k.CreatedAt}, {artifact.OrderUpdatedAt, k.UpdatedAt}, {artifact.OrderName, k.Name},
			{artifact.OrderType, k.Type}, {artifact.OrderScannedAt, k.ScannedAt},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(artifactapi.ArtifactInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[artifact.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
