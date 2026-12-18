package authrest

import (
	"context"
	"net/http"

	"github.com/lablup/backend.ai/internal/api/httpctx"
	"github.com/lablup/backend.ai/internal/api/rest/auth/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Handler implements the generated strict server interface of the tag. Every operation answers
// 501: the contract is fixed and the Stories that follow fill in the operations.
//
// The routes are mounted with httpctx.Middleware. A handler reads the login-start cookie
// (`StartCookieName`) with httpctx.Cookie, issues the session cookie and expires the login-start
// cookie in one response with httpctx.SetCookie with the constructors of cookie.go (ExpiredSessionCookie, ExpiredStartCookie), and gives a redirect
// plugin the raw httpctx.Query and httpctx.PostForm.
type Handler struct{}

// Mount registers the routes of the tag on mux below baseURL.
func Mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  problem.RequestError,
		ResponseErrorHandlerFunc: problem.ResponseError,
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		// httpctx gives the handlers the cookies and the raw query and form of the request.
		Middlewares:      []gen.MiddlewareFunc{httpctx.Middleware},
		BaseRouter:       mux,
		BaseURL:          baseURL,
		ErrorHandlerFunc: problem.RequestError,
	})
}

func notImplemented(op errcode.Operation) error {
	return errcode.NewSystem("auth", op, errcode.NotImplemented).WithMsg("this operation is not implemented yet")
}

// DiscoverLoginOption is not implemented yet.
func (*Handler) DiscoverLoginOption(context.Context, gen.DiscoverLoginOptionRequestObject) (gen.DiscoverLoginOptionResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// Login is not implemented yet.
func (*Handler) Login(context.Context, gen.LoginRequestObject) (gen.LoginResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

// GetLoginOptions is not implemented yet.
func (*Handler) GetLoginOptions(context.Context, gen.GetLoginOptionsRequestObject) (gen.GetLoginOptionsResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// ContinueLogin is not implemented yet.
func (*Handler) ContinueLogin(context.Context, gen.ContinueLoginRequestObject) (gen.ContinueLoginResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

// GetLoginState is not implemented yet.
func (*Handler) GetLoginState(context.Context, gen.GetLoginStateRequestObject) (gen.GetLoginStateResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// Logout is not implemented yet.
func (*Handler) Logout(context.Context, gen.LogoutRequestObject) (gen.LogoutResponseObject, error) {
	return nil, notImplemented(errcode.SoftDelete)
}

// BackchannelLogout is not implemented yet.
func (*Handler) BackchannelLogout(context.Context, gen.BackchannelLogoutRequestObject) (gen.BackchannelLogoutResponseObject, error) {
	return nil, notImplemented(errcode.SoftDelete)
}

// GetRedirectLoginCallback is not implemented yet.
func (*Handler) GetRedirectLoginCallback(context.Context, gen.GetRedirectLoginCallbackRequestObject) (gen.GetRedirectLoginCallbackResponseObject, error) {
	return nil, notImplemented(errcode.Read)
}

// PostRedirectLoginCallback is not implemented yet.
func (*Handler) PostRedirectLoginCallback(context.Context, gen.PostRedirectLoginCallbackRequestObject) (gen.PostRedirectLoginCallbackResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}

// StartRedirectLogin is not implemented yet.
func (*Handler) StartRedirectLogin(context.Context, gen.StartRedirectLoginRequestObject) (gen.StartRedirectLoginResponseObject, error) {
	return nil, notImplemented(errcode.Create)
}
