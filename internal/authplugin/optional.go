package authplugin

import (
	"context"
	"log/slog"
	"net/url"
)

// Session is a login session as a plugin sees it.
type Session struct {
	Issuer             string
	Subject            string
	ExternalSessionRef string
	// RefreshToken is the decrypted refresh token. Do not log it.
	RefreshToken string
	// IDToken is the decrypted ID token of the login, for the `id_token_hint` of a logout. Do
	// not log it.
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
	// RefreshToken replaces the stored refresh token. Empty keeps it.
	RefreshToken string
	// IDToken replaces the stored ID token. Empty keeps it.
	IDToken string
}

// Refresher is the optional contract that rechecks the external state of an account at every
// interval. A method without it keeps its sessions until their lifetime ends.
//
// Core rechecks an identity, not a session: the Session it passes has the issuer and the
// subject of the identity and the refresh token, ID token and external session reference of the
// most recent login session of that identity. When the identity has no login session, the
// token fields are empty and only the subject is set.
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
}

// BackchannelLogouter is the optional contract that receives the logout call of the IdP.
type BackchannelLogouter interface {
	// VerifyBackchannelLogout verifies the call and returns the session it ends. It returns
	// ErrInvalidCredentials for a call that does not verify.
	VerifyBackchannelLogout(ctx context.Context, req BackchannelRequest) (BackchannelLogout, error)
}
