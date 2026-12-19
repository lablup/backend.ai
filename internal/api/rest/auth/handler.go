package authrest

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/lablup/backend.ai/internal/api/httpctx"
	"github.com/lablup/backend.ai/internal/api/rest/auth/gen"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// Handler implements the generated strict server interface of the tag. The credential login, its
// steps, the logout, the redirect login (the start, the callback by GET and POST, and the
// back-channel logout) and the TOTP enrollment of the acting user are served by Ops.
//
// The routes are mounted with httpctx.Middleware. A handler reads the login-start cookie
// (`StartCookieName`) with httpctx.Cookie, issues the session cookie and expires the login-start
// cookie in one response with httpctx.SetCookie with the constructors of cookie.go
// (ExpiredSessionCookie, ExpiredStartCookie), and gives a redirect plugin the raw httpctx.Query
// and httpctx.PostForm.
type Handler struct {
	ops Ops
}

// Mount registers the routes of the tag on mux below baseURL.
func Mount(mux *http.ServeMux, baseURL string, ops Ops, v *validate.Validator) {
	strict := gen.NewStrictHandlerWithOptions(&Handler{ops: ops}, []gen.StrictMiddlewareFunc{v.Middleware()}, gen.StrictHTTPServerOptions{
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

// cookie reads a cookie of the request, empty when the request has none.
func cookie(ctx context.Context, name string) (string, error) {
	v, _, err := httpctx.Cookie(ctx, name)
	return v, err
}

// setCookies issues the cookies of a result: the login-start cookie of the first step, and the
// session cookie of the end of a login, which also ends the login-start cookie.
func setCookies(ctx context.Context, r login.Result) error {
	if r.Start != nil {
		if err := httpctx.SetCookie(ctx, StartCookie(r.Start.Value, r.Start.Expires, false)); err != nil {
			return err
		}
	}
	if r.Session != nil {
		if err := httpctx.SetCookie(ctx, SessionCookie(r.Session.Value, r.Session.Expires)); err != nil {
			return err
		}
		return httpctx.SetCookie(ctx, ExpiredStartCookie(false))
	}
	return nil
}

func stepOf(s login.Step) gen.LoginStep {
	out := gen.LoginStep{Status: gen.LoginStatus(s.Status), ExpiresAt: s.ExpiresAt}
	if s.Challenge != "" {
		c := s.Challenge
		out.Challenge = &c
	}
	if s.TOTP != nil {
		out.Totp = &gen.TotpEnrollment{Secret: s.TOTP.Secret, Uri: s.TOTP.URI}
	}
	if s.Status == login.StatusInputRequired {
		fields := make([]gen.LoginField, len(s.Fields))
		for i, f := range s.Fields {
			fields[i] = gen.LoginField{Name: f.Name, Label: f.Label, Secret: f.Secret}
		}
		out.Fields = &fields
		if s.Prompt != "" {
			prompt := s.Prompt
			out.Prompt = &prompt
		}
	}
	if s.Link != nil {
		out.Link = &gen.LoginLink{Issuer: s.Link.Issuer, AccountName: s.Link.AccountName}
	}
	if len(s.Sessions) > 0 {
		sessions := make([]gen.LoginSessionSummary, len(s.Sessions))
		for i, v := range s.Sessions {
			sessions[i] = gen.LoginSessionSummary{
				Id: openapi_types.UUID(v.ID.UUID()), ClientType: v.ClientType, ClientIp: v.ClientIP,
				CreatedAt: v.CreatedAt, LastAccessedAt: v.LastAccessedAt,
			}
		}
		out.Sessions = &sessions
	}
	return out
}

// DiscoverLoginOption picks the instance of an email domain.
func (h *Handler) DiscoverLoginOption(ctx context.Context, req gen.DiscoverLoginOptionRequestObject) (gen.DiscoverLoginOptionResponseObject, error) {
	slug, err := h.ops.Discover(ctx, string(req.Body.Email))
	if err != nil {
		return nil, err
	}
	return gen.DiscoverLoginOption200JSONResponse(gen.DiscoverResult{Slug: slug}), nil
}

// GetLoginOptions lists the login methods.
func (h *Handler) GetLoginOptions(ctx context.Context, _ gen.GetLoginOptionsRequestObject) (gen.GetLoginOptionsResponseObject, error) {
	options, err := h.ops.LoginOptions(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]gen.LoginOption, len(options))
	for i, o := range options {
		form := gen.Credential
		if o.Redirect {
			form = gen.Redirect
		}
		items[i] = gen.LoginOption{Slug: o.Slug, Name: o.Name, Form: form, UsernameLabel: o.UsernameLabel, PasswordLabel: o.PasswordLabel}
	}
	return gen.GetLoginOptions200JSONResponse(gen.LoginOptions{Items: items}), nil
}

// Login logs in with a credential method.
func (h *Handler) Login(ctx context.Context, req gen.LoginRequestObject) (gen.LoginResponseObject, error) {
	in := login.Input{Slug: req.Body.Slug, Username: req.Body.Username, Password: req.Body.Password}
	if req.Body.Challenge != nil {
		in.Challenge = *req.Body.Challenge
		start, err := cookie(ctx, StartCookieName)
		if err != nil {
			return nil, err
		}
		in.Start = start
	}
	r, err := h.ops.Login(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := setCookies(ctx, r); err != nil {
		return nil, err
	}
	return gen.Login200JSONResponse{Body: stepOf(r.Step)}, nil
}

// ContinueLogin takes a step of a login.
func (h *Handler) ContinueLogin(ctx context.Context, req gen.ContinueLoginRequestObject) (gen.ContinueLoginResponseObject, error) {
	start, err := cookie(ctx, StartCookieName)
	if err != nil {
		return nil, err
	}
	in := login.ContinueInput{Challenge: req.Body.Challenge, Code: req.Body.Code, NewPassword: req.Body.NewPassword, ConfirmLink: req.Body.ConfirmLink}
	if req.Body.Inputs != nil {
		in.Inputs = *req.Body.Inputs
	}
	if req.Body.EndSessionIds != nil {
		for _, id := range *req.Body.EndSessionIds {
			in.EndSessionIDs = append(in.EndSessionIDs, entity.NewFieldID[entity.LoginSessionKind](uuid.UUID(id)))
		}
	}
	r, err := h.ops.Continue(ctx, in, start)
	if err != nil {
		return nil, err
	}
	if err := setCookies(ctx, r); err != nil {
		return nil, err
	}
	return gen.ContinueLogin200JSONResponse{Body: stepOf(r.Step)}, nil
}

// GetLoginState reissues the challenge of the login in progress.
func (h *Handler) GetLoginState(ctx context.Context, _ gen.GetLoginStateRequestObject) (gen.GetLoginStateResponseObject, error) {
	start, err := cookie(ctx, StartCookieName)
	if err != nil {
		return nil, err
	}
	r, err := h.ops.State(ctx, start)
	if err != nil {
		return nil, err
	}
	return gen.GetLoginState200JSONResponse(stepOf(r.Step)), nil
}

// Logout ends the login session of the session cookie and expires the cookie.
func (h *Handler) Logout(ctx context.Context, _ gen.LogoutRequestObject) (gen.LogoutResponseObject, error) {
	session, err := cookie(ctx, SessionCookieName)
	if err != nil {
		return nil, err
	}
	url, err := h.ops.Logout(ctx, session)
	if cookieErr := httpctx.SetCookie(ctx, ExpiredSessionCookie()); cookieErr != nil {
		return nil, cookieErr
	}
	if err != nil {
		return nil, err
	}
	var logoutURL *string
	if url != "" {
		logoutURL = &url
	}
	return gen.Logout200JSONResponse{Body: gen.LogoutResult{LogoutUrl: logoutURL}}, nil
}

// EnrollTotp begins the enrollment of a TOTP key for the acting user, who sends its current password
// when it has one.
func (h *Handler) EnrollTotp(ctx context.Context, request gen.EnrollTotpRequestObject) (gen.EnrollTotpResponseObject, error) {
	var password *string
	if request.Body != nil {
		password = request.Body.Password
	}
	e, err := h.ops.EnrollTOTP(ctx, password)
	if err != nil {
		return nil, err
	}
	return gen.EnrollTotp200JSONResponse(gen.TotpEnrollment{Secret: e.Secret, Uri: e.URI}), nil
}

// ActivateTotp activates the key the acting user began.
func (h *Handler) ActivateTotp(ctx context.Context, req gen.ActivateTotpRequestObject) (gen.ActivateTotpResponseObject, error) {
	if err := h.ops.ActivateTOTP(ctx, req.Body.Code); err != nil {
		return nil, err
	}
	return gen.ActivateTotp200JSONResponse(gen.TotpStatus{Activated: true}), nil
}

// DisableTotp removes the key of the acting user.
func (h *Handler) DisableTotp(ctx context.Context, req gen.DisableTotpRequestObject) (gen.DisableTotpResponseObject, error) {
	if err := h.ops.DisableTOTP(ctx, req.Body.Code); err != nil {
		return nil, err
	}
	return gen.DisableTotp200JSONResponse(gen.TotpStatus{Activated: false}), nil
}

// BackchannelLogout passes the whole form of the IdP to the plugin of the instance.
func (h *Handler) BackchannelLogout(ctx context.Context, req gen.BackchannelLogoutRequestObject) (gen.BackchannelLogoutResponseObject, error) {
	form, err := httpctx.PostForm(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.ops.BackchannelLogout(ctx, req.Slug, form); err != nil {
		return nil, err
	}
	return gen.BackchannelLogout200Response{}, nil
}

// GetRedirectLoginCallback takes the callback by GET with the raw query.
func (h *Handler) GetRedirectLoginCallback(ctx context.Context, req gen.GetRedirectLoginCallbackRequestObject) (gen.GetRedirectLoginCallbackResponseObject, error) {
	query, err := httpctx.Query(ctx)
	if err != nil {
		return nil, err
	}
	location, err := h.callback(ctx, login.CallbackInput{Slug: req.Slug, Method: http.MethodGet, Query: query})
	if err != nil {
		return nil, err
	}
	return gen.GetRedirectLoginCallback302Response{Headers: gen.GetRedirectLoginCallback302ResponseHeaders{Location: location}}, nil
}

// PostRedirectLoginCallback takes the callback by POST with the raw form.
func (h *Handler) PostRedirectLoginCallback(ctx context.Context, req gen.PostRedirectLoginCallbackRequestObject) (gen.PostRedirectLoginCallbackResponseObject, error) {
	form, err := httpctx.PostForm(ctx)
	if err != nil {
		return nil, err
	}
	location, err := h.callback(ctx, login.CallbackInput{Slug: req.Slug, Method: http.MethodPost, Form: form})
	if err != nil {
		return nil, err
	}
	return gen.PostRedirectLoginCallback302Response{Headers: gen.PostRedirectLoginCallback302ResponseHeaders{Location: location}}, nil
}

// callback runs the callback with the login-start cookie and issues the cookies of its result.
// It returns the address the browser goes to.
func (h *Handler) callback(ctx context.Context, in login.CallbackInput) (string, error) {
	start, err := cookie(ctx, StartCookieName)
	if err != nil {
		return "", err
	}
	in.Start = start
	r, err := h.ops.Callback(ctx, in)
	if err != nil {
		return "", err
	}
	if err := setCookies(ctx, r.Result); err != nil {
		return "", err
	}
	return r.Location, nil
}

// StartRedirectLogin answers where the browser goes at the IdP and issues the login-start cookie.
// The cookie is SameSite=None: the callback of an IdP may be a POST from another site.
func (h *Handler) StartRedirectLogin(ctx context.Context, req gen.StartRedirectLoginRequestObject) (gen.StartRedirectLoginResponseObject, error) {
	in := login.RedirectInput{Slug: req.Slug}
	if req.Body.RedirectTo != nil {
		in.RedirectTo = *req.Body.RedirectTo
	}
	started, err := h.ops.StartRedirect(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := httpctx.SetCookie(ctx, StartCookie(started.Start.Value, started.Start.Expires, true)); err != nil {
		return nil, err
	}
	var body gen.RedirectStart
	if started.Redirect.PostForm != nil {
		body.PostForm = &gen.PostForm{Action: started.Redirect.PostForm.Action, Fields: started.Redirect.PostForm.Fields}
	} else {
		u := started.Redirect.URL
		body.RedirectUrl = &u
	}
	return gen.StartRedirectLogin200JSONResponse{Body: body}, nil
}
