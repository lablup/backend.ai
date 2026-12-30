package middleware

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressfrontendid "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/gatewayauth"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// removeHeader lists the headers Envoy removes from an allowed request before the app gets it.
const removeHeader = "x-envoy-auth-headers-to-remove"

// The reasons a refusal is logged with. None tells whether the host has a frontend.
const (
	reasonNoComponentToken = "no_component_token"
	reasonDenied           = "denied"
)

// AppAccessStore is what ExtAuthz reads.
type AppAccessStore interface {
	// LookupAppFrontend reads the frontend of the address in the authenticated group of the
	// ingress gateway of the component token.
	LookupAppFrontend(ctx context.Context, component ingressfrontend.TokenHash, address ingressfrontend.AppAddress) (ingressfrontend.AppFrontend, bool, error)
	// LookupAppCredential reads the token row of the presented token.
	LookupAppCredential(ctx context.Context, of ingress.IngressID, presented ingressfrontend.PresentedToken) (ingressfrontend.AccessCredential, bool, error)
	// LookupAppLogin reads the login session of the app cookie of the frontend by its hash.
	LookupAppLogin(ctx context.Context, frontend ingressfrontendid.FrontendID, cookieHash []byte) (entity.LoginSessionID, bool, error)
	// CheckOpenApp decides the UPDATE of the acting user on the ingress; a refusal is errcode
	// Forbidden.
	CheckOpenApp(ctx context.Context, of ingress.IngressID) error
}

// RoleMapper maps the value of users.role. It fails for a role it does not know.
type RoleMapper interface {
	SystemRole(userRole string) (rbac.SystemRole, error)
}

// AppLoginSessions is what ExtAuthz reads and writes of the login session of an app cookie.
type AppLoginSessions interface {
	SessionToucher
	// LookupSessionByID reads a login session and its user.
	LookupSessionByID(ctx context.Context, id entity.LoginSessionID) (login.SessionCredential, bool, error)
}

// ExtAuthz answers the Envoy ext_authz (HTTP) request of an app request (BEP-1092). The request
// has the method, the host and the headers of the request of the app, and its path follows
// gatewayauth.AuthPath. The path, the query and the body are not read. 200 allows the request and
// names the headers to remove (and gives the Cookie header without the cookies of the login when
// other cookies are left), 401 refuses it, and a 5xx, which Envoy refuses too, is a failure.
// It is outside the authentication of the users: Envoy proves itself with the component token.
type ExtAuthz struct {
	deps ExtAuthzDeps
}

// ExtAuthzDeps are what ExtAuthz judges with.
type ExtAuthzDeps struct {
	Store    AppAccessStore
	Sessions AppLoginSessions
	Roles    RoleMapper
	// Now is the clock of the expiry.
	Now func() time.Time
	// SessionIdleLimit is that of the session cookie authenticator.
	SessionIdleLimit time.Duration
}

// NewExtAuthz returns the handler.
func NewExtAuthz(d ExtAuthzDeps) *ExtAuthz { return &ExtAuthz{deps: d} }

// verdict is how a request is answered: the reason of a refusal, or the headers to remove and the
// Cookie header of the request of the app, empty to leave it.
type verdict struct {
	refused string
	remove  []string
	cookie  string
}

// forward allows a request: the app gets it without the headers of remove and without the cookies
// of the login.
func forward(cookies ingressfrontend.AppCookies, remove ...string) verdict {
	out := verdict{remove: remove}
	switch {
	case !cookies.Removed:
	case cookies.Rest == "":
		out.remove = append(out.remove, "cookie")
	default:
		out.cookie = cookies.Rest
	}
	return out
}

func denied() verdict { return verdict{refused: reasonDenied} }

// ServeHTTP implements http.Handler. It logs no path or query, a panic included: they are those of
// the app and may hold its secrets.
func (h *ExtAuthz) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	recoverWith(refuse, http.HandlerFunc(h.serve)).ServeHTTP(w, r)
}

func (h *ExtAuthz) serve(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	got, err := h.judge(r)
	switch {
	case err != nil:
		refuse(w, r, errcode.NewSystem("auth", "authorize_app", errcode.Internal).Wrap(err))
	case got.refused != "":
		refuse(w, r, errcode.NewSystem("auth", "authorize_app", errcode.Unauthorized).WithMsg("the request is not allowed"))
	default:
		w.Header().Set(removeHeader, strings.Join(got.remove, ","))
		if got.cookie != "" {
			w.Header().Set("Cookie", got.cookie)
		}
		w.WriteHeader(http.StatusOK)
	}
	requestID, _ := requestctx.RequestIDFrom(r.Context())
	slog.InfoContext(r.Context(), "ext_authz", "method", r.Method, "allowed", err == nil && got.refused == "",
		"reason", got.refused, "duration", time.Since(start), "request_id", requestID)
}

// refuse is problem.Write without the path in the log.
func refuse(w http.ResponseWriter, r *http.Request, err error) {
	status, body := problem.Of(err)
	problem.Log(r.Context(), problem.Failure{Status: status, Code: body.ErrorCode, Err: err, Attrs: []slog.Attr{slog.String("method", r.Method)}})
	w.Header().Set("Content-Type", problem.ContentType)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// judge applies the rows of the request decision table of BEP-1092 in order.
func (h *ExtAuthz) judge(r *http.Request) (verdict, error) {
	ctx := r.Context()
	component := r.Header.Values(gatewayauth.TokenHeader)
	if len(component) != 1 || component[0] == "" {
		return verdict{refused: reasonNoComponentToken}, nil
	}
	address, ok := ingressfrontend.ParseAppHost(r.Host)
	if !ok {
		return denied(), nil
	}
	frontend, found, err := h.deps.Store.LookupAppFrontend(ctx, ingressfrontend.HashComponentToken(component[0]), address)
	if err != nil || !found {
		return denied(), err
	}
	cookies := ingressfrontend.SplitAppCookies(r.Header.Values("Cookie"))
	// A preflight carries no credential; the app or the Gateway answers it.
	if r.Method == http.MethodOptions && r.Header.Get("Origin") != "" && r.Header.Get("Access-Control-Request-Method") != "" {
		return forward(cookies, gatewayauth.TokenHeader), nil
	}
	allowed, err := h.judgeAccessToken(r, frontend)
	if err != nil {
		return denied(), err
	}
	if allowed {
		return forward(cookies, gatewayauth.TokenHeader, "authorization"), nil
	}
	allowed, err = h.judgeAppCookie(r, appCookieRequest{frontend: frontend, address: address, cookies: cookies.App})
	if err != nil || !allowed {
		return denied(), err
	}
	// An Authorization header that is not an allowed access token is that of the app.
	return forward(cookies, gatewayauth.TokenHeader), nil
}

// judgeAccessToken reports whether the access token of the request allows it.
func (h *ExtAuthz) judgeAccessToken(r *http.Request, frontend ingressfrontend.AppFrontend) (bool, error) {
	ctx := r.Context()
	presented, ok := ingressfrontend.ParseAuthorization(r.Header.Values("Authorization"))
	if !ok {
		return false, nil
	}
	cred, found, err := h.deps.Store.LookupAppCredential(ctx, frontend.IngressID, presented)
	if err != nil || !found || !cred.Allows(frontend.IngressID, presented, h.deps.Now()) {
		return false, err
	}
	if cred.User == nil {
		return true, nil
	}
	return h.mayOpen(ctx, appUser{id: cred.User.ID, role: cred.User.Role, domain: cred.User.DomainID}, frontend.IngressID)
}

type appCookieRequest struct {
	frontend ingressfrontend.AppFrontend
	address  ingressfrontend.AppAddress
	// cookies are the values of the app cookie.
	cookies []string
}

// judgeAppCookie reports whether the app cookie of the request allows it, and records the use of
// its login session if it does. A request with two app cookies is refused: a browser holds one
// cookie of a __Host- name for a host.
func (h *ExtAuthz) judgeAppCookie(r *http.Request, in appCookieRequest) (bool, error) {
	ctx := r.Context()
	source := ingressfrontend.BrowserSource{
		Method:    r.Method,
		FetchSite: strings.Join(r.Header.Values("Sec-Fetch-Site"), ","),
		FetchMode: strings.Join(r.Header.Values("Sec-Fetch-Mode"), ","),
		Origins:   r.Header.Values("Origin"),
	}
	if len(in.cookies) != 1 || !in.address.AllowsSource(source) {
		return false, nil
	}
	hash, ok := login.HashSecret(in.cookies[0])
	if !ok {
		return false, nil
	}
	id, found, err := h.deps.Store.LookupAppLogin(ctx, in.frontend.ID, hash)
	if err != nil || !found {
		return false, err
	}
	cred, found, err := h.deps.Sessions.LookupSessionByID(ctx, id)
	now := h.deps.Now()
	if err != nil || !found || !cred.Valid(now, h.deps.SessionIdleLimit) {
		return false, err
	}
	allowed, err := h.mayOpen(ctx, appUser{id: cred.UserID, role: cred.UserRole, domain: cred.DomainID}, in.frontend.IngressID)
	if err != nil || !allowed {
		return false, err
	}
	recordSessionUse(ctx, h.deps.Sessions, sessionUse{cred: cred, now: now, idleLimit: h.deps.SessionIdleLimit})
	return true, nil
}

// appUser is the user an app request is made for. role is the value of users.role.
type appUser struct {
	id     entity.UserID
	role   string
	domain entity.DomainID
}

// mayOpen reports whether the user has the UPDATE of the ingress.
func (h *ExtAuthz) mayOpen(ctx context.Context, u appUser, of ingress.IngressID) (bool, error) {
	role, err := h.deps.Roles.SystemRole(u.role)
	if err != nil {
		return false, err
	}
	user := requestctx.ActorUser{ID: u.id, Role: role, DomainID: u.domain}
	err = h.deps.Store.CheckOpenApp(requestctx.WithActor(ctx, requestctx.UserActor(user, user)), of)
	if kind, ok := errcode.KindOf(err); ok && kind == errcode.Forbidden {
		return false, nil
	}
	return err == nil, err
}
