package artifactrevisionsrest

import (
	"context"
	"net/http"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/artifactapi"
	"github.com/lablup/backend.ai/internal/api/pageinput"
	"github.com/lablup/backend.ai/internal/api/rest/artifactrevisions/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/restfilter"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/artifactrevision"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Handler implements the generated strict server interface of the tag.
type Handler struct {
	ops artifactapi.RevisionOps
}

// Mount registers the routes of the tag on mux below baseURL. The strict server checks the
// request body with v before a handler runs.
func Mount(mux *http.ServeMux, baseURL string, ops artifactapi.RevisionOps, v *validate.Validator) {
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

// GetArtifactRevision reads one artifact revision.
func (h *Handler) GetArtifactRevision(ctx context.Context, req gen.GetArtifactRevisionRequestObject) (gen.GetArtifactRevisionResponseObject, error) {
	v, err := h.ops.Get(ctx, revisionID(req.ArtifactRevisionId))
	if err != nil {
		return nil, err
	}
	return gen.GetArtifactRevision200JSONResponse(response(v)), nil
}

// ImportArtifactRevision requests the import of a revision.
func (h *Handler) ImportArtifactRevision(ctx context.Context, req gen.ImportArtifactRevisionRequestObject) (gen.ImportArtifactRevisionResponseObject, error) {
	var in artifactrevision.ImportInput
	if req.Body != nil {
		in = importInput(*req.Body)
	}
	v, err := h.ops.Import(ctx, revisionID(req.ArtifactRevisionId), in)
	if err != nil {
		return nil, err
	}
	return gen.ImportArtifactRevision202JSONResponse(response(v)), nil
}

// PartialBulkImportArtifactRevision requests the import of each revision of the items.
func (h *Handler) PartialBulkImportArtifactRevision(ctx context.Context, req gen.PartialBulkImportArtifactRevisionRequestObject) (gen.PartialBulkImportArtifactRevisionResponseObject, error) {
	items := make([]artifactrevision.ImportItem, len(req.Body.Items))
	for i, it := range req.Body.Items {
		items[i] = artifactrevision.ImportItem{ID: revisionID(it.Id), Input: importInput(*it.Input)}
	}
	res, err := h.ops.PartialBulkImport(ctx, items)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkImportArtifactRevision202JSONResponse(payload(res)), nil
}

// CancelArtifactRevisionImport cancels the import of a revision.
func (h *Handler) CancelArtifactRevisionImport(ctx context.Context, req gen.CancelArtifactRevisionImportRequestObject) (gen.CancelArtifactRevisionImportResponseObject, error) {
	v, err := h.ops.Cancel(ctx, revisionID(req.ArtifactRevisionId))
	if err != nil {
		return nil, err
	}
	return gen.CancelArtifactRevisionImport200JSONResponse(response(v)), nil
}

// CleanupArtifactRevision requests the removal of the files of a revision.
func (h *Handler) CleanupArtifactRevision(ctx context.Context, req gen.CleanupArtifactRevisionRequestObject) (gen.CleanupArtifactRevisionResponseObject, error) {
	v, err := h.ops.Cleanup(ctx, revisionID(req.ArtifactRevisionId))
	if err != nil {
		return nil, err
	}
	return gen.CleanupArtifactRevision202JSONResponse(response(v)), nil
}

// PartialBulkCleanupArtifactRevision requests the removal of the files of each revision of the ids.
func (h *Handler) PartialBulkCleanupArtifactRevision(ctx context.Context, req gen.PartialBulkCleanupArtifactRevisionRequestObject) (gen.PartialBulkCleanupArtifactRevisionResponseObject, error) {
	ids := make([]entity.ArtifactRevisionID, len(req.Body.Ids))
	for i, id := range req.Body.Ids {
		ids[i] = revisionID(id)
	}
	res, err := h.ops.PartialBulkCleanup(ctx, ids)
	if err != nil {
		return nil, err
	}
	return gen.PartialBulkCleanupArtifactRevision202JSONResponse(payload(res)), nil
}

// ApproveArtifactRevision approves a revision that needs an approval.
func (h *Handler) ApproveArtifactRevision(ctx context.Context, req gen.ApproveArtifactRevisionRequestObject) (gen.ApproveArtifactRevisionResponseObject, error) {
	v, err := h.ops.Approve(ctx, revisionID(req.ArtifactRevisionId))
	if err != nil {
		return nil, err
	}
	return gen.ApproveArtifactRevision200JSONResponse(response(v)), nil
}

// RejectArtifactRevision rejects a revision that needs an approval.
func (h *Handler) RejectArtifactRevision(ctx context.Context, req gen.RejectArtifactRevisionRequestObject) (gen.RejectArtifactRevisionResponseObject, error) {
	v, err := h.ops.Reject(ctx, revisionID(req.ArtifactRevisionId))
	if err != nil {
		return nil, err
	}
	return gen.RejectArtifactRevision200JSONResponse(response(v)), nil
}

// AdminSearchArtifactRevisions reads one page of artifact revisions.
func (h *Handler) AdminSearchArtifactRevisions(ctx context.Context, req gen.AdminSearchArtifactRevisionsRequestObject) (gen.AdminSearchArtifactRevisionsResponseObject, error) {
	var in artifactrevision.SearchInput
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
	out := gen.ArtifactRevisionPage{Items: make([]gen.ArtifactRevision, 0, len(res.Items)), TotalCount: res.Total}
	for _, v := range res.Items {
		out.Items = append(out.Items, response(v))
	}
	return gen.AdminSearchArtifactRevisions200JSONResponse(out), nil
}

func revisionID(id openapi_types.UUID) entity.ArtifactRevisionID {
	return entity.NewFieldID[entity.ArtifactRevisionKind](id)
}

func importInput(b gen.ImportArtifactRevisionInput) artifactrevision.ImportInput {
	in := artifactrevision.ImportInput{StoragePrefix: b.StoragePrefix, Force: b.Force != nil && *b.Force}
	if b.TargetVfolderId != nil {
		id := entity.NewID[entity.VFolderKind](*b.TargetVfolderId)
		in.TargetVFolderID = &id
	}
	if b.CredentialId != nil {
		id := entity.NewID[entity.CredentialKind](*b.CredentialId)
		in.CredentialID = &id
	}
	return in
}

func response(v artifactrevision.Revision) gen.ArtifactRevision {
	out := gen.ArtifactRevision{
		Id: v.ID.UUID(), ArtifactId: v.ArtifactID.UUID(), Version: v.Version, Readme: v.Readme, SizeBytes: v.SizeBytes,
		Digest: v.Digest, State: gen.ArtifactRevisionState(v.State), SourceCreatedAt: v.SourceCreatedAt,
		SourceUpdatedAt: v.SourceUpdatedAt, StoragePrefix: v.StoragePrefix, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
	}
	if v.DesiredState != artifactrevision.NoRequest {
		d := gen.ArtifactRevisionDesiredState(v.DesiredState)
		out.DesiredState = &d
	}
	if v.RemoteState != nil {
		r := gen.ArtifactRemoteState(*v.RemoteState)
		out.RemoteState = &r
	}
	if v.TargetVFolderID != nil {
		id := v.TargetVFolderID.UUID()
		out.TargetVfolderId = &id
	}
	if v.StorageNamespaceID != nil {
		id := v.StorageNamespaceID.UUID()
		out.StorageNamespaceId = &id
	}
	results := v.VerifierResults()
	out.VerificationResults = make([]gen.ArtifactVerificationResult, len(results))
	for i, r := range results {
		md := make([]gen.ArtifactVerifierMetadata, len(r.Metadata))
		for j, kv := range r.Metadata {
			md[j] = gen.ArtifactVerifierMetadata{Key: kv.Key, Value: kv.Value}
		}
		out.VerificationResults[i] = gen.ArtifactVerificationResult{
			Verifier: r.Verifier, Success: r.Success, InfectedCount: r.InfectedCount, ScannedCount: r.ScannedCount,
			ScanTimeSeconds: float32(r.ScanTimeSeconds), ScannedAt: r.ScannedAt, Metadata: md, Error: r.Error,
		}
	}
	return out
}

func payload(res query.Partial[entity.ArtifactRevisionID, artifactrevision.Revision]) gen.PartialBulkArtifactRevisionPayload {
	out := gen.PartialBulkArtifactRevisionPayload{
		Successes: make([]gen.ArtifactRevision, 0, len(res.Successes)),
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
func orders(keys []gen.ArtifactRevisionOrderBy) ([]query.Order[artifactrevision.OrderField], error) {
	out := make([]query.Order[artifactrevision.OrderField], 0, len(keys))
	for _, k := range keys {
		for _, e := range []struct {
			field artifactrevision.OrderField
			dir   *gen.OrderDirection
		}{
			{artifactrevision.OrderCreatedAt, k.CreatedAt}, {artifactrevision.OrderUpdatedAt, k.UpdatedAt},
			{artifactrevision.OrderVersion, k.Version}, {artifactrevision.OrderSizeBytes, k.SizeBytes},
			{artifactrevision.OrderState, k.State},
		} {
			if e.dir == nil {
				continue
			}
			d, err := restfilter.Direction(artifactapi.RevisionInvalidFilter, *e.dir)
			if err != nil {
				return nil, err
			}
			out = append(out, query.Order[artifactrevision.OrderField]{Field: e.field, Direction: d})
		}
	}
	return out, nil
}
