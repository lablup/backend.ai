package middleware

import (
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"time"

	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// returnQuery is the query of the address of the WebUI that names where to go after its login.
const returnQuery = "redirect_to"

// AppLoginStore is what AppLogin reads and writes.
type AppLoginStore interface {
	// LookupAuthenticatedFrontend reads the frontend of the address in an authenticated group.
	LookupAuthenticatedFrontend(ctx context.Context, address ingressfrontend.AppAddress) (ingressfrontend.AppFrontend, bool, error)
	// CreateAccessLogin saves the access login with the UPDATE of the acting user on the ingress;
	// a refusal is errcode Forbidden.
	CreateAccessLogin(ctx context.Context, in ingressfrontend.AccessLogin) error
}

// AppLoginDeps are what AppLogin works with.
type AppLoginDeps struct {
	Store AppLoginStore
	// Sessions authenticates the session cookie.
	Sessions *SessionAuthenticator
	// Now is the clock of the expiry of a code.
	Now func() time.Time
	// LoginCheckURL is the public address of this handler. Empty refuses a browser that is not
	// logged in.
	LoginCheckURL string
	// WebUIURL is the address of the WebUI, which has the login.
	WebUIURL string
}

// AppLogin is the login check of the apps (BEP-1092), a page a browser opens. It issues a
// one-time code to a logged-in user with the UPDATE of the ingress of the address and sends the
// browser to the callback of that address. A browser that is not logged in goes to the WebUI with
// the login check address to return to. It authenticates by the session cookie itself, and sends
// a browser to the WebUI or to the address of a registered frontend only.
//
// A link of another site can open it with a state of its choice. The code then goes to the app
// address with that state, and the callback takes it only with the state cookie of the same
// browser.
type AppLogin struct {
	deps AppLoginDeps
}

// NewAppLogin returns the handler.
func NewAppLogin(d AppLoginDeps) *AppLogin { return &AppLogin{deps: d} }

// ServeHTTP implements http.Handler.
func (h *AppLogin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	location, err := h.location(r)
	if err != nil {
		problem.Write(w, r, err)
		return
	}
	redirect(w, location)
}

// redirect answers 302 with no body, so that no cache keeps the address and no Referer names it.
func redirect(w http.ResponseWriter, location string) {
	w.Header().Set("Location", location)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(http.StatusFound)
}

// appLoginError is an error of the login check.
func appLoginError(kind errcode.Kind, msg string) *errcode.Error {
	return errcode.NewSystem("auth", "authorize_app", kind).WithMsg(msg)
}

// location is where the login check sends the browser.
func (h *AppLogin) location(r *http.Request) (string, error) {
	// This path is outside ActAs and runs as the user of the cookie, so the header is refused
	// and not ignored.
	if len(r.Header.Values(ActAsHeader)) > 0 {
		return "", appLoginError(errcode.Forbidden, "the login check does not act as another user")
	}
	// Another app of the site can send the session cookie with an image or a fetch, and the route
	// of GET takes HEAD too: neither opens a page, and neither gets a code.
	if !opensPage(r) {
		return "", appLoginError(errcode.InvalidInput, "open the login check as a page")
	}
	check, ok := ingressfrontend.ParseLoginCheck(r.URL.Query())
	stateHash, isSecret := login.HashSecret(check.State)
	if !ok || !isSecret {
		return "", appLoginError(errcode.InvalidInput, "the login check needs the host of an app address, the state and a path of that address")
	}
	who, err := h.deps.Sessions.signedIn(r)
	if kind, ok := errcode.KindOf(err); ok && kind == errcode.Unauthorized && h.deps.LoginCheckURL != "" {
		return h.deps.WebUIURL + "?" + url.Values{returnQuery: {check.URL(h.deps.LoginCheckURL)}}.Encode(), nil
	}
	if err != nil {
		return "", err
	}
	actor := requestctx.UserActor(who.user, who.user)
	actor.Method = requestctx.AuthMethodLoginSession
	return h.issue(requestctx.WithActor(r.Context(), actor), codeRequest{who: who, check: check, stateHash: stateHash})
}

// codeRequest is a login check of a logged-in browser.
type codeRequest struct {
	who       signedIn
	check     ingressfrontend.LoginCheck
	stateHash []byte
}

// issue makes the code of the request and returns the callback that takes it. An address with no
// frontend is refused as one the user may not open.
func (h *AppLogin) issue(ctx context.Context, in codeRequest) (string, error) {
	refused := appLoginError(errcode.Forbidden, "you may not open this app")
	frontend, found, err := h.deps.Store.LookupAuthenticatedFrontend(ctx, in.check.Address)
	if err != nil {
		return "", err
	}
	if !found {
		return "", refused
	}
	code, err := login.NewSecret(rand.Reader)
	if err != nil {
		return "", errcode.NewSystem("auth", "authorize_app", errcode.Internal).Wrap(err)
	}
	err = h.deps.Store.CreateAccessLogin(ctx, ingressfrontend.AccessLogin{
		Frontend: frontend, SessionID: in.who.session,
		CodeHash: code.Hash, CodeExpiresAt: h.deps.Now().Add(ingressfrontend.CodeLifetime),
		StateHash: in.stateHash, ReturnPath: in.check.ReturnPath,
	})
	if kind, ok := errcode.KindOf(err); ok && kind == errcode.Forbidden {
		return "", refused
	}
	if err != nil {
		return "", err
	}
	return in.check.Address.CallbackURL(code.Value, in.check.State), nil
}
