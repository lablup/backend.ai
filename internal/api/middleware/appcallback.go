package middleware

// The callback of an app address, which turns the code of a login check into the app cookie
// (BEP-1092).

import (
	"crypto/rand"
	"net/http"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// callbackRefusal is the one answer of every callback that is not taken, so that it does not tell
// which check failed. The browser is not sent to the login check again, which could repeat without
// end.
func callbackRefusal() verdict {
	return verdict{refused: reasonCallback, message: "the login to the app was not completed; open the address of the app again"}
}

// callbackQuery is the code of a callback and the state it was asked with.
type callbackQuery struct{ codeHash, stateHash []byte }

// readCallback reads a GET with one code, one state and one state cookie equal to that state.
func readCallback(r *http.Request, stateCookies []string) (callbackQuery, bool) {
	q := r.URL.Query()
	if r.Method != http.MethodGet || len(q["code"]) != 1 || len(q["state"]) != 1 ||
		len(stateCookies) != 1 || stateCookies[0] != q.Get("state") {
		return callbackQuery{}, false
	}
	codeHash, codeOK := login.HashSecret(q.Get("code"))
	stateHash, stateOK := login.HashSecret(q.Get("state"))
	return callbackQuery{codeHash: codeHash, stateHash: stateHash}, codeOK && stateOK
}

// judgeCallback answers the callback: it takes the code once, for a valid login session whose
// user has the UPDATE of the ingress of the frontend, and sends the browser to the path it first
// opened with a new app cookie and without the state cookie.
func (h *ExtAuthz) judgeCallback(r *http.Request, in appCookieRequest) (verdict, error) {
	ctx := r.Context()
	asked, ok := readCallback(r, in.cookies)
	if !ok {
		return callbackRefusal(), nil
	}
	id, found, err := h.deps.Store.LookupAppCode(ctx, asked.codeHash)
	if err != nil || !found {
		return callbackRefusal(), err
	}
	cred, found, err := h.deps.Sessions.LookupSessionByID(ctx, id)
	now := h.deps.Now()
	if err != nil || !found || !cred.Valid(now, h.deps.SessionIdleLimit) {
		return callbackRefusal(), err
	}
	ctx, err = h.actingAs(ctx, appUser{
		id: cred.UserID, role: cred.UserRole, domain: cred.DomainID, method: requestctx.AuthMethodLoginSession,
	})
	if err != nil {
		return callbackRefusal(), err
	}
	cookie, err := login.NewSecret(rand.Reader)
	if err != nil {
		return callbackRefusal(), err
	}
	returnPath, err := h.deps.Store.ExchangeAppCode(ctx, ingressfrontend.CodeExchange{
		Frontend: in.frontend, SessionID: id,
		CodeHash: asked.codeHash, StateHash: asked.stateHash, CookieHash: cookie.Hash, Now: now,
	})
	if kind, ok := errcode.KindOf(err); ok && (kind == errcode.NotFound || kind == errcode.Forbidden) {
		return callbackRefusal(), nil
	}
	if err != nil {
		return callbackRefusal(), err
	}
	state := loginCookie(ingressfrontend.StateCookieName, "")
	state.MaxAge = -1
	return verdict{refused: reasonLoggedIn, send: &sendTo{
		location: in.address.ReturnAddress(returnPath),
		cookies:  []*http.Cookie{loginCookie(ingressfrontend.AppCookieName, cookie.Value), state},
	}}, nil
}
