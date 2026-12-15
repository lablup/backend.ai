package resourceallocationsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/rest/resourceallocations/gen"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

func unsupported(op errcode.Operation) error {
	return errcode.NewEntity(entity.ResourceAllocationKind{}.FieldType(), op, errcode.NotImplemented).WithMsg("the resource allocation reads are not implemented")
}

// EffectiveResourceLimits is not implemented.
func (h *Handler) EffectiveResourceLimits(context.Context, gen.EffectiveResourceLimitsRequestObject) (gen.EffectiveResourceLimitsResponseObject, error) {
	return nil, unsupported(errcode.Read)
}

// AdminEffectiveResourceLimits is not implemented.
func (h *Handler) AdminEffectiveResourceLimits(context.Context, gen.AdminEffectiveResourceLimitsRequestObject) (gen.AdminEffectiveResourceLimitsResponseObject, error) {
	return nil, unsupported(errcode.Read)
}

// AdminAggregateResourceAllocations is not implemented.
func (h *Handler) AdminAggregateResourceAllocations(context.Context, gen.AdminAggregateResourceAllocationsRequestObject) (gen.AdminAggregateResourceAllocationsResponseObject, error) {
	return nil, unsupported(errcode.Search)
}

// ScopedAggregateResourceAllocations is not implemented.
func (h *Handler) ScopedAggregateResourceAllocations(context.Context, gen.ScopedAggregateResourceAllocationsRequestObject) (gen.ScopedAggregateResourceAllocationsResponseObject, error) {
	return nil, unsupported(errcode.Search)
}

// ScopedSearchResourceAllocations is not implemented.
func (h *Handler) ScopedSearchResourceAllocations(context.Context, gen.ScopedSearchResourceAllocationsRequestObject) (gen.ScopedSearchResourceAllocationsResponseObject, error) {
	return nil, unsupported(errcode.Search)
}

// AdminSearchResourceAllocations is not implemented.
func (h *Handler) AdminSearchResourceAllocations(context.Context, gen.AdminSearchResourceAllocationsRequestObject) (gen.AdminSearchResourceAllocationsResponseObject, error) {
	return nil, unsupported(errcode.Search)
}

// ResourcePresetAvailabilities is not implemented.
func (h *Handler) ResourcePresetAvailabilities(context.Context, gen.ResourcePresetAvailabilitiesRequestObject) (gen.ResourcePresetAvailabilitiesResponseObject, error) {
	return nil, unsupported(errcode.Read)
}
