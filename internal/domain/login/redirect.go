package login

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// PostForm is a form the browser submits to the IdP by POST.
type PostForm struct {
	Action string
	Fields map[string]string
}

// Redirect is where the method sends the browser: an address, or a form. Carry is what the method
// needs at the callback; the login keeps it encrypted with the state.
type Redirect struct {
	URL      string
	PostForm *PostForm
	Carry    []byte
}

// CallbackRequest is the callback of the IdP as the method reads it.
type CallbackRequest struct {
	// Method is the HTTP method of the callback, GET or POST.
	Method string
	// Query and Form are every parameter the request carried.
	Query, Form url.Values
	CallbackURL string
	// Carry is the Carry of the Redirect the method made.
	Carry []byte
}

// ExternalSession is what an IdP gives that a login session keeps: the reference of its session at
// the IdP and the ID token, for the logout at the IdP.
type ExternalSession struct {
	SessionRef string `json:"session_ref,omitempty"`
	IDToken    string `json:"id_token,omitempty"`
}

// AccountName is the name of the account to show with a link: the username, else the email, else
// nil.
func (e External) AccountName() *string {
	for _, v := range []string{e.Profile.Username, e.Profile.Email} {
		if v != "" {
			return &v
		}
	}
	return nil
}

// PendingLink is an external account the policy reauth_link holds until its user logs in to an
// existing account and confirms. A challenge keeps it encrypted. The ACR of the identity decides,
// with the instance, whether the second factor of the link path is skipped.
type PendingLink struct {
	External External `json:"external"`
}

// CallbackVerdict is the answer of a redirect method to a callback: the identity it verified, or
// the failure.
type CallbackVerdict struct {
	Identity External
	Session  ExternalSession
	Failure  *Failure
}

// BeginVerdict is the answer of a method to Begin.
type BeginVerdict struct {
	Redirect Redirect
	Failure  *Failure
}

// RedirectMethod is a login method that sends the browser to the IdP.
type RedirectMethod interface {
	Method
	// Begin makes the redirect to the IdP. state goes to the IdP and comes back in the callback.
	// A method that cannot reach the IdP is a Failure of the verdict, and an error is a failure
	// of the server.
	Begin(ctx context.Context, state, callbackURL string) (BeginVerdict, error)
	// Callback verifies the callback. A callback that does not verify is a Failure of the
	// verdict, and an error is a failure of the server.
	Callback(ctx context.Context, req CallbackRequest) (CallbackVerdict, error)
}

// LogoutRequest is the session that ends, as the method of the instance is told.
type LogoutRequest struct {
	Issuer, Subject string
	ExternalSession
	// PostLogoutURL is where the IdP sends the browser after the logout.
	PostLogoutURL string
}

// Logouter is a method that gives the address that ends the session at the IdP.
type Logouter interface {
	// LogoutURL returns the address, empty when the IdP has none.
	LogoutURL(ctx context.Context, req LogoutRequest) (string, error)
}

// BackchannelLogout is what a verified back-channel logout names: the sessions of the account
// whose reference is SessionRef, or every session of the account when it is empty. Subject is
// empty when the call names the session only.
type BackchannelLogout struct {
	Issuer, Subject, SessionRef string
}

// BackchannelVerdict is the answer of a method to a back-channel logout call.
type BackchannelVerdict struct {
	Logout  BackchannelLogout
	Failure *Failure
	// Forget takes the verified call back, so that a retry of the IdP verifies again: it is called
	// when the sessions could not be ended. Nil for none.
	Forget func()
}

// BackchannelLogouter is a method that receives the logout call of the IdP.
type BackchannelLogouter interface {
	// VerifyBackchannelLogout verifies the call: one that does not verify is a Failure of the
	// verdict.
	VerifyBackchannelLogout(ctx context.Context, form url.Values) (BackchannelVerdict, error)
}

// RedirectInput is the input of the start of a redirect login.
type RedirectInput struct {
	Slug string
	// RedirectTo is the address to return to after the login. Empty is the default.
	RedirectTo string
}

// RedirectStarted is the answer to the start of a redirect login: where the browser goes, and
// the login-start cookie that binds the login to it.
type RedirectStarted struct {
	Redirect Redirect
	Start    Cookie
}

// CallbackInput is the input of the callback of a redirect login.
type CallbackInput struct {
	Slug string
	// Method, Query and Form are those of the request. Start is the login-start cookie.
	Method      string
	Query, Form url.Values
	Start       string
}

// CallbackResult is the answer to the callback: where the browser goes, and the cookies.
type CallbackResult struct {
	// Location is the post-login address.
	Location string
	// Result carries the session cookie when the login is done; when steps remain, its Step says
	// which, and the login-start cookie stays the one of the browser.
	Result Result
}

// NewRedirect is the state of a redirect login to store: the challenge row of the status
// redirect, found by the hash of the state and the hash of the login-start cookie.
type NewRedirect struct {
	StateHash       []byte
	StartCookieHash []byte
	ProviderID      entity.AuthProviderID
	// Carry is what the callback needs, encrypted by the store.
	Carry     []byte
	CreatedAt time.Time
	ExpiresAt time.Time
}

// RedirectState is a stored redirect login that a callback used up.
type RedirectState struct {
	ProviderID entity.AuthProviderID
	Carry      []byte
}

// RevokedSession is the login session a logout ended and what its method is told.
type RevokedSession struct {
	// Found is false when no active session had the token: nothing is revoked.
	Found bool
	// ProviderID is the instance the session logged in with; nil when it has none.
	ProviderID *entity.AuthProviderID
	// Issuer and Subject are those of the identity of the user at that instance, empty when it has none.
	Issuer, Subject string
	ExternalSession
}

// ExternalLogout is the sessions a back-channel logout ends.
type ExternalLogout struct {
	ProviderID entity.AuthProviderID
	BackchannelLogout
	Now time.Time
}

// RedirectOptions are the addresses of the redirect logins.
type RedirectOptions struct {
	// CallbackBase is the address the auth API paths hang under, the public address of the server
	// with the API prefix. Empty when the server has no public address.
	CallbackBase string
	// ReturnOrigins are the origins an absolute address to return to may have: the origins of the WebUI.
	ReturnOrigins []string
	// DefaultReturn is the address to return to when the request names none. Empty is `/`.
	DefaultReturn string
}

// DefaultReturnAddress is the address after a login that names none.
func (o RedirectOptions) DefaultReturnAddress() string {
	if o.DefaultReturn == "" {
		return "/"
	}
	return o.DefaultReturn
}

// ReturnAddress returns the address to return to after the login: the default for an empty
// request, a path of this server (one `/`, no `//` or `\`), or an address of one of ReturnOrigins.
// The bool is false for any other address.
func (o RedirectOptions) ReturnAddress(requested string) (string, bool) {
	if requested == "" {
		return o.DefaultReturnAddress(), true
	}
	if strings.ContainsAny(requested, "\\\r\n\t") || strings.ContainsFunc(requested, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", false
	}
	if strings.HasPrefix(requested, "/") {
		return requested, !strings.HasPrefix(requested, "//")
	}
	u, err := url.Parse(requested)
	if err != nil || u.User != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", false
	}
	origin := u.Scheme + "://" + u.Host
	for _, allowed := range o.ReturnOrigins {
		if strings.EqualFold(origin, allowed) {
			return requested, true
		}
	}
	return "", false
}
