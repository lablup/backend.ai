package kernelgroupsrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/kernelgroups/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Handler implements the generated strict server interface of the tag. Every operation answers
// not implemented: no store reads the rows under a kernel group.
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

func unsupported() error {
	return errcode.NewEntity(entity.KernelGroupKind{}.FieldType(), errcode.Search, errcode.NotImplemented).WithMsg("the nested reads of a kernel group are not implemented")
}

// SearchKernelGroupEnvironsOfKernelGroup is not implemented.
func (h *Handler) SearchKernelGroupEnvironsOfKernelGroup(context.Context, gen.SearchKernelGroupEnvironsOfKernelGroupRequestObject) (gen.SearchKernelGroupEnvironsOfKernelGroupResponseObject, error) {
	return nil, unsupported()
}

// SearchKernelGroupResourceSlotsOfKernelGroup is not implemented.
func (h *Handler) SearchKernelGroupResourceSlotsOfKernelGroup(context.Context, gen.SearchKernelGroupResourceSlotsOfKernelGroupRequestObject) (gen.SearchKernelGroupResourceSlotsOfKernelGroupResponseObject, error) {
	return nil, unsupported()
}

// SearchKernelGroupVFolderMountsOfKernelGroup is not implemented.
func (h *Handler) SearchKernelGroupVFolderMountsOfKernelGroup(context.Context, gen.SearchKernelGroupVFolderMountsOfKernelGroupRequestObject) (gen.SearchKernelGroupVFolderMountsOfKernelGroupResponseObject, error) {
	return nil, unsupported()
}
