package resourceallocationsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/resourceallocations/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// Handler implements the generated strict server interface of the tag. No store reads the
// rows of the tag yet, so every operation answers not implemented.
type Handler struct{}

// Mount registers the routes of the tag on mux below baseURL. It is the line the routes of
// the manager app add for the tag.
func Mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

func unsupported() error { return session.NotSupported(errcode.Read, "the resource allocation reads") }

// EffectiveResourceLimits is not supported yet.
func (h *Handler) EffectiveResourceLimits(context.Context, gen.EffectiveResourceLimitsRequestObject) (gen.EffectiveResourceLimitsResponseObject, error) {
	return nil, unsupported()
}

// AdminEffectiveResourceLimits is not supported yet.
func (h *Handler) AdminEffectiveResourceLimits(context.Context, gen.AdminEffectiveResourceLimitsRequestObject) (gen.AdminEffectiveResourceLimitsResponseObject, error) {
	return nil, unsupported()
}

// AdminAggregateResourceAllocations is not supported yet.
func (h *Handler) AdminAggregateResourceAllocations(context.Context, gen.AdminAggregateResourceAllocationsRequestObject) (gen.AdminAggregateResourceAllocationsResponseObject, error) {
	return nil, unsupported()
}

// ScopedAggregateResourceAllocations is not supported yet.
func (h *Handler) ScopedAggregateResourceAllocations(context.Context, gen.ScopedAggregateResourceAllocationsRequestObject) (gen.ScopedAggregateResourceAllocationsResponseObject, error) {
	return nil, unsupported()
}

// ScopedSearchResourceAllocations is not supported yet.
func (h *Handler) ScopedSearchResourceAllocations(context.Context, gen.ScopedSearchResourceAllocationsRequestObject) (gen.ScopedSearchResourceAllocationsResponseObject, error) {
	return nil, unsupported()
}

// AdminSearchResourceAllocations is not supported yet.
func (h *Handler) AdminSearchResourceAllocations(context.Context, gen.AdminSearchResourceAllocationsRequestObject) (gen.AdminSearchResourceAllocationsResponseObject, error) {
	return nil, unsupported()
}

// ResourcePresetAvailabilities is not supported yet.
func (h *Handler) ResourcePresetAvailabilities(context.Context, gen.ResourcePresetAvailabilitiesRequestObject) (gen.ResourcePresetAvailabilitiesResponseObject, error) {
	return nil, unsupported()
}
