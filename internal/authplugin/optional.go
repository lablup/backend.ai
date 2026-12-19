package authplugin

import (
	"context"
	"log/slog"
	"net/url"
)

// Session is what a plugin is told about an account: the identity and, for a logout, the login
// session.
type Session struct {
	Issuer             string
	Subject            string
	ExternalSessionRef string
	// RefreshToken is the decrypted refresh token of the identity. Empty when the identity has
	// none. Do not log it.
	RefreshToken string
	// IDToken is the decrypted ID token of the login session, for the `id_token_hint` of a
	// logout. Empty in a recheck, which is of the identity. Do not log it.
	IDToken string
}

// LogValue hides the refresh token and the ID token.
func (s Session) LogValue() slog.Value {
	return slog.GroupValue(slog.String("issuer", s.Issuer), slog.String("subject", s.Subject))
}

// String hides the refresh token and the ID token.
func (s Session) String() string { return "Session{" + s.Issuer + " " + s.Subject + "}" }

// GoString hides the refresh token and the ID token.
func (s Session) GoString() string { return s.String() }

// Refreshed is the result of Refresher.
type Refreshed struct {
	// RefreshToken replaces the refresh token of the identity. Empty keeps it.
	RefreshToken string
	// IDToken is the ID token the IdP issued at the refresh. Core stores it in the most recent
	// login session of the identity. Empty keeps the stored one.
	IDToken string
}

// LogValue hides the refresh token and the ID token.
func (r Refreshed) LogValue() slog.Value { return slog.GroupValue() }

// String hides the refresh token and the ID token.
func (r Refreshed) String() string { return "Refreshed{}" }

// GoString hides the refresh token and the ID token.
func (r Refreshed) GoString() string { return r.String() }

// Refresher is the optional contract that rechecks the external state of an account at every
// interval. A method without it keeps its sessions until their lifetime ends.
//
// Core rechecks an identity, not a session: the Session it passes has the issuer and the
// subject of the identity and the refresh token of the identity (`user_identities.refresh_token`),
// and no ID token or external session reference. An identity with no refresh token is passed
// without one. The login stores the refresh token of the Assertion in the identity, and a
// Refreshed that carries a new one replaces it. Core runs one recheck for an identity at a time
// (a row lock, or `FOR UPDATE SKIP LOCKED`) and replaces the token only when the stored value
// is still the one it read.
type Refresher interface {
	// Refresh returns ErrRevoked when the IdP no longer accepts the account, ErrUnavailable when
	// it cannot tell, and ErrUndecided when it needs a refresh token the Session does not have.
	// Core counts ErrUnavailable and revokes only after several in a row.
	Refresh(ctx context.Context, s Session) (Refreshed, error)
}

// LogoutRequest is the input of Logouter.
type LogoutRequest struct {
	Session
	// PostLogoutURL is where the IdP sends the browser after the logout. It is the post-login
	// address, same origin as the WebUI.
	PostLogoutURL string
}

// Logouter is the optional contract that gives the address that ends the session at the IdP.
type Logouter interface {
	// LogoutURL returns the address the browser goes to, or empty when the IdP has none.
	LogoutURL(ctx context.Context, req LogoutRequest) (string, error)
}

// BackchannelRequest is the back-channel logout call of the IdP: a POST with a form.
type BackchannelRequest struct {
	Form url.Values
}

// BackchannelLogout is what a verified back-channel logout names. A session matches when its
// ExternalSessionRef equals the one given, or, when it is empty, every session of the account.
type BackchannelLogout struct {
	Issuer             string
	Subject            string
	ExternalSessionRef string
	// Forget takes the call back: the method forgets the logout token it recorded, so a retry of
	// the IdP verifies again. The caller calls it when it could not end the sessions. Nil when the
	// method records nothing.
	Forget func()
}

// BackchannelLogouter is the optional contract that receives the logout call of the IdP.
type BackchannelLogouter interface {
	// VerifyBackchannelLogout verifies the call and returns the session it ends. It returns
	// ErrInvalidCredentials for a call that does not verify. A call that verifies is recorded
	// as used until Forget of the result is called.
	VerifyBackchannelLogout(ctx context.Context, req BackchannelRequest) (BackchannelLogout, error)
}
