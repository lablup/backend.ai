package authprovidersrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/rest/authproviders/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Handler implements the generated strict server interface of the tag. Every operation answers
// 501: the contract is fixed and the Stories that follow fill in the operations.
type Handler struct{}

// Mount registers the routes of the tag on mux below baseURL.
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

func notImplemented(op errcode.Operation) error {
	return errcode.NewSystem("auth-provider", op, errcode.NotImplemented).WithMsg("this operation is not implemented yet")
}

// AdminCreateAuthProvider is not implemented yet.
func (*Handler) AdminCreateAuthProvider(context.Context, gen.AdminCreateAuthProviderRequestObject) (gen.AdminCreateAuthProviderResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

// PartialBulkPurgeAuthProvider is not implemented yet.
func (*Handler) PartialBulkPurgeAuthProvider(context.Context, gen.PartialBulkPurgeAuthProviderRequestObject) (gen.PartialBulkPurgeAuthProviderResponseObject, error) {
	return nil, notImplemented(errcode.Purge)
}

// PartialBulkUpdateAuthProvider is not implemented yet.
func (*Handler) PartialBulkUpdateAuthProvider(context.Context, gen.PartialBulkUpdateAuthProviderRequestObject) (gen.PartialBulkUpdateAuthProviderResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// AdminSearchAuthProviders is not implemented yet.
func (*Handler) AdminSearchAuthProviders(context.Context, gen.AdminSearchAuthProvidersRequestObject) (gen.AdminSearchAuthProvidersResponseObject, error) {
	return nil, notImplemented(errcode.Search)
}

// GetAuthProviderTypes is not implemented yet.
func (*Handler) GetAuthProviderTypes(context.Context, gen.GetAuthProviderTypesRequestObject) (gen.GetAuthProviderTypesResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// AdminDisableAuthProviderType is not implemented yet.
func (*Handler) AdminDisableAuthProviderType(context.Context, gen.AdminDisableAuthProviderTypeRequestObject) (gen.AdminDisableAuthProviderTypeResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// AdminEnableAuthProviderType is not implemented yet.
func (*Handler) AdminEnableAuthProviderType(context.Context, gen.AdminEnableAuthProviderTypeRequestObject) (gen.AdminEnableAuthProviderTypeResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// GetAuthProvider is not implemented yet.
func (*Handler) GetAuthProvider(context.Context, gen.GetAuthProviderRequestObject) (gen.GetAuthProviderResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// UpdateAuthProvider is not implemented yet.
func (*Handler) UpdateAuthProvider(context.Context, gen.UpdateAuthProviderRequestObject) (gen.UpdateAuthProviderResponseObject, error) {
	return nil, notImplemented(errcode.Update)
}

// PurgeAuthProvider is not implemented yet.
func (*Handler) PurgeAuthProvider(context.Context, gen.PurgeAuthProviderRequestObject) (gen.PurgeAuthProviderResponseObject, error) {
	return nil, notImplemented(errcode.Purge)
}

// TestAuthProvider is not implemented yet.
func (*Handler) TestAuthProvider(context.Context, gen.TestAuthProviderRequestObject) (gen.TestAuthProviderResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}
