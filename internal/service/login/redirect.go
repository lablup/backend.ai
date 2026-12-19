package loginservice

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
)

// redirectFailureName is the name the failed callbacks of an instance are counted under, with the
// instance and the client address: the callback names no user before it verifies.
const redirectFailureName = "redirect"

// redirectCarry is what the login keeps of a redirect login while the browser is at the IdP: the
// carry of the method and the address to return to.
type redirectCarry struct {
	Plugin   []byte `json:"plugin,omitempty"`
	ReturnTo string `json:"return_to"`
}

func notFound(op errcode.Operation) error {
	return errcode.NewSystem(login.ErrorDomain, op, errcode.NotFound).WithMsg("no login method of this kind has the slug")
}

// redirectMethod opens the redirect method of the instance the slug names. It is NotFound for a
// slug that names no instance, an instance that does not take a login, and a method that is not a
// redirect method.
func (f *Flow) redirectMethod(ctx context.Context, op errcode.Operation, slug string) (redirectTarget, error) {
	inst, found, err := f.d.Store.InstanceBySlug(ctx, slug)
	if err != nil {
		return redirectTarget{}, internal(op, err)
	}
	if !found || !f.usable(inst) {
		return redirectTarget{}, notFound(op)
	}
	m, err := f.method(inst)
	if err != nil {
		return redirectTarget{}, internal(op, err)
	}
	rm, ok := m.(login.RedirectMethod)
	if !ok || m.Form() != login.FormRedirect {
		return redirectTarget{}, notFound(op)
	}
	return redirectTarget{inst: inst, method: rm}, nil
}

// redirectTarget is an instance and its redirect method.
type redirectTarget struct {
	inst   login.Instance
	method login.RedirectMethod
}

// callbackURL is the address of the callback of the instance, the one registered at the IdP.
func (f *Flow) callbackURL(op errcode.Operation, slug string) (string, error) {
	cb := authprovider.AddressesOf(f.d.Redirect.CallbackBase, slug, true, false).Callback
	if cb == "" {
		return "", internal(op, fmt.Errorf("the server has no public address to make the callback address of %q from", slug))
	}
	return cb, nil
}

// StartRedirect sends the browser to the IdP of the instance the slug names and issues the
// login-start cookie that binds the login to it. The state is a one-time secret of this login: its
// hash and the carry of the method are stored with the hash of the cookie.
func (f *Flow) StartRedirect(ctx context.Context, in login.RedirectInput) (login.RedirectStarted, error) {
	const op = errcode.Create
	returnTo, ok := f.d.Redirect.ReturnAddress(in.RedirectTo)
	if !ok {
		return login.RedirectStarted{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("redirect_to must be a path or an address of the WebUI")
	}
	target, err := f.redirectMethod(ctx, op, in.Slug)
	if err != nil {
		return login.RedirectStarted{}, err
	}
	inst, rm := target.inst, target.method
	callback, err := f.callbackURL(op, inst.Slug)
	if err != nil {
		return login.RedirectStarted{}, err
	}
	state, err := login.NewSecret(f.d.Rand)
	if err != nil {
		return login.RedirectStarted{}, internal(op, err)
	}
	start, err := login.NewSecret(f.d.Rand)
	if err != nil {
		return login.RedirectStarted{}, internal(op, err)
	}
	begun, err := rm.Begin(ctx, state.Value, callback)
	if err != nil {
		return login.RedirectStarted{}, internal(op, fmt.Errorf("the redirect method failed: %w", err))
	}
	if begun.Failure != nil {
		if begun.Failure.Class == login.FailureUnavailable {
			return login.RedirectStarted{}, errcode.NewSystem(login.ErrorDomain, op, errcode.BadGateway).WithMsg("the login method is unavailable").Wrap(begun.Failure.Err)
		}
		return login.RedirectStarted{}, internal(op, fmt.Errorf("the redirect method failed: %s", begun.Failure.Class))
	}
	redirect := begun.Redirect
	carry, err := json.Marshal(redirectCarry{Plugin: redirect.Carry, ReturnTo: returnTo})
	if err != nil {
		return login.RedirectStarted{}, internal(op, err)
	}
	now := f.now()
	expires := now.Add(f.d.Options.StartCookieTTL)
	err = f.d.Store.IssueRedirect(ctx, login.NewRedirect{
		StateHash: state.Hash, StartCookieHash: start.Hash, ProviderID: inst.ID, Carry: carry, CreatedAt: now, ExpiresAt: expires,
	})
	if err != nil {
		return login.RedirectStarted{}, internal(op, err)
	}
	redirect.Carry = nil
	return login.RedirectStarted{Redirect: redirect, Start: login.Cookie{Value: start.Value, Expires: expires}}, nil
}

// callbackOp is the operation of a callback: the GET reads and the POST creates, as the API names them.
func callbackOp(method string) errcode.Operation {
	if method == http.MethodGet {
		return errcode.Read
	}
	return errcode.Create
}

// Callback takes the callback of the IdP. It is used once and only with the login-start cookie of
// the browser that started the login. The method verifies it, the resolver tells the user, and the
// login goes on as after a credential: the second factor, the steps and the session.
func (f *Flow) Callback(ctx context.Context, in login.CallbackInput) (login.CallbackResult, error) {
	op := callbackOp(in.Method)
	target, err := f.redirectMethod(ctx, op, in.Slug)
	if err != nil {
		return login.CallbackResult{}, err
	}
	inst, rm := target.inst, target.method
	ref, ok := redirectRef(in)
	if !ok {
		return login.CallbackResult{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("the state or the login-start cookie is missing or does not match")
	}
	key := loginfailure.CredentialKey(inst.Slug, redirectFailureName, clientIP(ctx))
	blocked, err := f.d.Failures.Blocked(ctx, key)
	if err != nil {
		return login.CallbackResult{}, internal(op, err)
	}
	if blocked {
		return login.CallbackResult{}, errcode.NewSystem(login.ErrorDomain, op, errcode.TooManyRequests).WithMsg("the login is blocked after too many failures")
	}
	saved, used, err := f.d.Store.ConsumeRedirect(ctx, ref, f.now())
	if err != nil {
		return login.CallbackResult{}, internal(op, err)
	}
	if !used || saved.ProviderID != inst.ID {
		return login.CallbackResult{}, errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("the state or the login-start cookie is missing or does not match")
	}
	var carry redirectCarry
	if err := json.Unmarshal(saved.Carry, &carry); err != nil {
		return login.CallbackResult{}, internal(op, fmt.Errorf("read the carry of a redirect login: %w", err))
	}
	callback, err := f.callbackURL(op, inst.Slug)
	if err != nil {
		return login.CallbackResult{}, err
	}
	verdict, err := rm.Callback(ctx, login.CallbackRequest{Method: in.Method, Query: in.Query, Form: in.Form, CallbackURL: callback, Carry: carry.Plugin})
	if err != nil {
		return login.CallbackResult{}, internal(op, fmt.Errorf("the redirect method failed: %w", err))
	}
	if verdict.Failure != nil {
		return login.CallbackResult{}, f.callbackFailure(ctx, op, key, *verdict.Failure)
	}
	a := attempt{inst: inst, key: key, startHash: ref.StartCookieHash, session: verdict.Session, redirect: true}
	res, err := f.external(ctx, a, verdict.Identity)
	if err != nil {
		return login.CallbackResult{}, err
	}
	if err := f.d.Failures.Clear(ctx, key); err != nil {
		slog.WarnContext(ctx, "clear the failure count of a redirect login", "error", err)
	}
	return login.CallbackResult{Location: carry.ReturnTo, Result: res}, nil
}

func redirectRef(in login.CallbackInput) (login.ChallengeRef, bool) {
	state := in.Query.Get("state")
	if in.Method == http.MethodPost {
		state = in.Form.Get("state")
	}
	return challengeRef(state, in.Start)
}

// callbackFailure turns a callback that did not verify into the answer and counts it.
func (f *Flow) callbackFailure(ctx context.Context, op errcode.Operation, key loginfailure.Key, failure login.Failure) error {
	switch failure.Class {
	case login.FailureInvalidCredentials:
		if err := f.d.Failures.Record(ctx, key); err != nil {
			slog.WarnContext(ctx, "count a failed redirect login", "error", err)
		}
		return login.Unauthorized(op)
	case login.FailureRejected:
		return errcode.NewSystem(login.ErrorDomain, op, errcode.Forbidden).WithMsg("the login method rejects the account")
	case login.FailureUnavailable:
		return errcode.NewSystem(login.ErrorDomain, op, errcode.BadGateway).WithMsg("the login method is unavailable").Wrap(failure.Err)
	}
	return internal(op, fmt.Errorf("the redirect method failed (%s)", failure.Class))
}

// logoutURL asks the method of the instance the revoked session logged in with for the address
// that ends the session at the IdP. A failure is logged: the session is ended and the logout is done.
func (f *Flow) logoutURL(ctx context.Context, s login.RevokedSession) string {
	if s.ProviderID == nil {
		return ""
	}
	inst, found, err := f.d.Store.InstanceByID(ctx, *s.ProviderID)
	if err != nil || !found || !f.d.Methods.Enabled(inst.Kind) {
		return ""
	}
	m, err := f.method(inst)
	if err != nil {
		slog.WarnContext(ctx, "open the method of a logout", "slug", inst.Slug, "error", err)
		return ""
	}
	lo, ok := m.(login.Logouter)
	if !ok {
		return ""
	}
	addr, err := lo.LogoutURL(ctx, login.LogoutRequest{
		Issuer: s.Issuer, Subject: s.Subject, ExternalSession: s.ExternalSession, PostLogoutURL: f.postLogoutURL(),
	})
	if err != nil {
		slog.WarnContext(ctx, "get the logout address of the IdP", "slug", inst.Slug, "error", err)
		return ""
	}
	return addr
}

// postLogoutURL is where the IdP sends the browser after the logout: the default address to
// return to, as an absolute address when the WebUI has an origin.
func (f *Flow) postLogoutURL() string {
	def := f.d.Redirect.DefaultReturnAddress()
	if u, err := url.Parse(def); err == nil && u.IsAbs() {
		return def
	}
	if len(f.d.Redirect.ReturnOrigins) > 0 {
		return f.d.Redirect.ReturnOrigins[0] + def
	}
	return ""
}

// BackchannelLogout takes the logout call of the IdP of the instance the slug names: the method
// verifies the logout token, and the login sessions it names are revoked. A call that names an
// account or a session that has none is answered as done.
func (f *Flow) BackchannelLogout(ctx context.Context, slug string, form url.Values) error {
	const op = errcode.SoftDelete
	inst, found, err := f.d.Store.InstanceBySlug(ctx, slug)
	if err != nil {
		return internal(op, err)
	}
	if !found || !f.d.Methods.Enabled(inst.Kind) {
		return notFound(op)
	}
	m, err := f.method(inst)
	if err != nil {
		return internal(op, err)
	}
	bm, ok := m.(login.BackchannelLogouter)
	if !ok {
		return notFound(op)
	}
	verdict, err := bm.VerifyBackchannelLogout(ctx, form)
	if err != nil {
		return internal(op, fmt.Errorf("the back-channel logout failed: %w", err))
	}
	if verdict.Failure != nil {
		if verdict.Failure.Class == login.FailureUnavailable {
			return errcode.NewSystem(login.ErrorDomain, op, errcode.BadGateway).WithMsg("the login method is unavailable").Wrap(verdict.Failure.Err)
		}
		return errcode.NewSystem(login.ErrorDomain, op, errcode.InvalidInput).WithMsg("the logout token does not verify")
	}
	_, err = f.d.Store.RevokeExternalSessions(ctx, login.ExternalLogout{
		ProviderID: inst.ID, BackchannelLogout: verdict.Logout, Now: f.now(),
	})
	if err != nil {
		// The IdP retries a call that failed: its token must not count as used.
		if verdict.Forget != nil {
			verdict.Forget()
		}
		return internal(op, err)
	}
	return nil
}
