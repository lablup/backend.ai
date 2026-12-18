package authplugin

import (
	"encoding/json"
	"errors"
	"log/slog"
)

// Profile is what the IdP says about the account. A value that the IdP does not send is empty.
type Profile struct {
	Username string
	Email    string
	// EmailVerified is true only when the IdP says it verified Email.
	EmailVerified bool
	FullName      string
}

// Assertion is the identity a plugin verified.
type Assertion struct {
	// Issuer and Subject identify the external account: Subject is immutable at the issuer. Core
	// links a user by (instance, Issuer, Subject), never by Email.
	Issuer  string
	Subject string
	Profile Profile
	// Claims are the raw claims of the IdP by name. The creation template and the membership
	// sync read the claim names the Descriptor declares.
	Claims map[string]json.RawMessage
	// ACR is the authentication context class the IdP reports. Empty when it reports none.
	ACR string
	// ExternalSessionRef is the reference of the session at the IdP (the `sid` of OIDC). Core
	// stores it in the login session. Empty when the IdP has none.
	ExternalSessionRef string
	// RefreshToken is the refresh token the IdP issued. Core stores it encrypted in the identity
	// (`user_identities.refresh_token`), replacing the one it had. Empty clears the stored one, so a token of an earlier IdP session
	// does not stay.
	RefreshToken string
	// IDToken is the ID token the IdP issued. Core stores it encrypted and gives it back in
	// Session for the logout request of the IdP. Empty when there is none.
	IDToken string
}

// Validate checks that the assertion names an account.
func (a Assertion) Validate() error {
	if a.Issuer == "" {
		return errors.New("assertion: Issuer is required")
	}
	if a.Subject == "" {
		return errors.New("assertion: Subject is required")
	}
	return nil
}

// LogValue hides the refresh token and the ID token.
func (a Assertion) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("issuer", a.Issuer), slog.String("subject", a.Subject),
		slog.Bool("has_refresh_token", a.RefreshToken != ""), slog.Bool("has_id_token", a.IDToken != ""),
	)
}

// String hides the refresh token and the ID token.
func (a Assertion) String() string { return "Assertion{" + a.Issuer + " " + a.Subject + "}" }

// GoString hides the refresh token and the ID token.
func (a Assertion) GoString() string { return a.String() }
