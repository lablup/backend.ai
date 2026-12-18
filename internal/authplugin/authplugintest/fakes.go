package authplugintest

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The kinds of the fake plugins.
const (
	FakeCredentialName entityext.Name = "fakecredential"
	FakeRedirectName   entityext.Name = "fakeredirect"
)

// FakeIssuer is the issuer of the assertions of the fake plugins.
const FakeIssuer = "https://fake.example"

// The special values of the fake credential method.
const (
	// FakeBlockedUser is a user the fake IdP rejects.
	FakeBlockedUser = "blocked"
	// FakeDownUser makes the fake IdP unavailable.
	FakeDownUser = "down"
	// FakeCode is the extra input of the user that needs a code.
	FakeCode = "123456"
	// FakeCodeUser is the user that is asked for FakeCode after the password.
	FakeCodeUser = "coded"
)

type fakeCredentialSettings struct {
	Users         map[string]string `json:"users" description:"password of each user name"`
	UsernameLabel string            `json:"username_label,omitempty" description:"label of the name input"`
	PasswordLabel string            `json:"password_label,omitempty" description:"label of the password input"`
}

type fakeCredentialSecret struct {
	BindPassword string `json:"bind_password,omitempty" description:"password of the service account"`
}

// FakeCredential is a credential method plugin with no outside. The users and their passwords
// are in `settings`. The user FakeBlockedUser is rejected, the user FakeDownUser makes the
// method unavailable, and the user FakeCodeUser is asked for FakeCode after the password.
type FakeCredential struct{}

// Descriptor declares the kind FakeCredentialName.
func (FakeCredential) Descriptor() authplugin.Descriptor {
	settings, err := entityext.NewShape[fakeCredentialSettings](nil)
	if err != nil {
		panic(err)
	}
	secret, err := entityext.NewShape[fakeCredentialSecret](nil)
	if err != nil {
		panic(err)
	}
	return authplugin.Descriptor{Name: FakeCredentialName, Settings: settings, Secret: secret, Claims: []string{"groups"}}
}

// Configure makes the method of one instance.
func (FakeCredential) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	s, err := entityext.DecodeSettings[fakeCredentialSettings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	return &fakeCredentialMethod{env: env, settings: s}, nil
}

type fakeCredentialMethod struct {
	env      authplugin.Env
	settings fakeCredentialSettings
}

func (m *fakeCredentialMethod) Check(context.Context) error {
	if len(m.settings.Users) == 0 {
		return errors.New("no user is configured")
	}
	return nil
}

func (m *fakeCredentialMethod) Form() authplugin.CredentialForm {
	return authplugin.CredentialForm{UsernameLabel: m.settings.UsernameLabel, PasswordLabel: m.settings.PasswordLabel}
}

func (m *fakeCredentialMethod) assertion(user string) authplugin.Assertion {
	return authplugin.Assertion{
		Issuer: FakeIssuer, Subject: "sub-" + user,
		Profile: authplugin.Profile{Username: user, Email: user + "@fake.example", EmailVerified: true},
		Claims:  map[string]json.RawMessage{"groups": json.RawMessage(`["fake"]`)},
	}
}

func (m *fakeCredentialMethod) Authenticate(_ context.Context, c authplugin.Credential) (authplugin.Assertion, error) {
	m.env.Logger.Debug("fake credential login", "credential", c)
	switch c.Username {
	case FakeDownUser:
		return authplugin.Assertion{}, authplugin.ErrUnavailable
	case FakeBlockedUser:
		if m.settings.Users[c.Username] == c.Password {
			return authplugin.Assertion{}, &authplugin.Rejected{Reason: "the account is blocked"}
		}
	}
	want, ok := m.settings.Users[c.Username]
	if !ok || want != c.Password {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	if c.Username == FakeCodeUser {
		return authplugin.Assertion{}, &authplugin.InputRequired{
			Prompt: "Enter the code", Fields: []authplugin.Field{{Name: "code", Label: "Code"}}, Carry: []byte(c.Username),
		}
	}
	return m.assertion(c.Username), nil
}

func (m *fakeCredentialMethod) Continue(_ context.Context, in authplugin.Continuation) (authplugin.Assertion, error) {
	user := string(in.Carry)
	if user == "" || in.Inputs["code"] != FakeCode {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	return m.assertion(user), nil
}

// FakeCredentialSettings returns the `settings` JSON of an instance with the users, the
// password of each by name.
func FakeCredentialSettings(users map[string]string) json.RawMessage {
	b, err := json.Marshal(fakeCredentialSettings{Users: users})
	if err != nil {
		panic(err)
	}
	return b
}

type fakeRedirectSettings struct {
	AuthorizeURL string `json:"authorize_url" description:"address the browser is sent to"`
	UsePost      bool   `json:"use_post,omitempty" description:"send the browser with a POST form"`
}

// FakeRedirect is a redirect method plugin with no outside, with the optional contracts
// Refresher, Logouter and BackchannelLogouter. The callback with the code FakeRedirectCode
// verifies; the code `denied` is rejected; any other code does not verify.
type FakeRedirect struct{}

// The values of the fake redirect method.
const (
	FakeRedirectCode    = "good-code"
	FakeRedirectDenied  = "denied"
	FakeRevokedToken    = "revoked-token"
	FakeRedirectSession = "idp-session-1"
)

// Descriptor declares the kind FakeRedirectName.
func (FakeRedirect) Descriptor() authplugin.Descriptor {
	settings, err := entityext.NewShape[fakeRedirectSettings](nil)
	if err != nil {
		panic(err)
	}
	return authplugin.Descriptor{Name: FakeRedirectName, Settings: settings}
}

// Configure makes the method of one instance.
func (FakeRedirect) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	s, err := entityext.DecodeSettings[fakeRedirectSettings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	return &fakeRedirectMethod{env: env, settings: s}, nil
}

type fakeRedirectMethod struct {
	env      authplugin.Env
	settings fakeRedirectSettings
}

func (m *fakeRedirectMethod) Check(context.Context) error {
	if _, err := url.Parse(m.settings.AuthorizeURL); err != nil {
		return err
	}
	return nil
}

func (m *fakeRedirectMethod) Begin(_ context.Context, req authplugin.BeginRequest) (authplugin.Redirect, error) {
	nonce := make([]byte, 8)
	if _, err := io.ReadFull(m.env.Rand, nonce); err != nil {
		return authplugin.Redirect{}, authplugin.ErrUnavailable
	}
	if m.settings.UsePost {
		return authplugin.Redirect{
			PostForm: &authplugin.PostForm{Action: m.settings.AuthorizeURL, Fields: map[string]string{"state": req.State, "redirect_uri": req.CallbackURL}},
			Carry:    nonce,
		}, nil
	}
	q := url.Values{"state": {req.State}, "redirect_uri": {req.CallbackURL}}
	return authplugin.Redirect{URL: m.settings.AuthorizeURL + "?" + q.Encode(), Carry: nonce}, nil
}

func (m *fakeRedirectMethod) HandleCallback(_ context.Context, req authplugin.CallbackRequest) (authplugin.Assertion, error) {
	values := req.Query
	if req.Method == http.MethodPost {
		values = req.Form
	}
	if len(req.Carry) == 0 {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	switch values.Get("code") {
	case FakeRedirectCode:
		return authplugin.Assertion{
			Issuer: FakeIssuer, Subject: "sub-redirect", ExternalSessionRef: FakeRedirectSession, RefreshToken: "refresh-1",
			Profile: authplugin.Profile{Username: "redirect", Email: "redirect@fake.example", EmailVerified: true},
		}, nil
	case FakeRedirectDenied:
		return authplugin.Assertion{}, &authplugin.Rejected{Reason: "access_denied"}
	}
	return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
}

func (m *fakeRedirectMethod) Refresh(_ context.Context, s authplugin.Session) (authplugin.Refreshed, error) {
	if s.RefreshToken == FakeRevokedToken {
		return authplugin.Refreshed{}, authplugin.ErrRevoked
	}
	return authplugin.Refreshed{RefreshToken: "refresh-2"}, nil
}

func (m *fakeRedirectMethod) LogoutURL(_ context.Context, req authplugin.LogoutRequest) (string, error) {
	return strings.TrimSuffix(m.settings.AuthorizeURL, "/") + "/logout?sid=" + url.QueryEscape(req.ExternalSessionRef), nil
}

func (m *fakeRedirectMethod) VerifyBackchannelLogout(_ context.Context, req authplugin.BackchannelRequest) (authplugin.BackchannelLogout, error) {
	if req.Form.Get("logout_token") != "good-logout" {
		return authplugin.BackchannelLogout{}, authplugin.ErrInvalidCredentials
	}
	return authplugin.BackchannelLogout{Issuer: FakeIssuer, Subject: "sub-redirect", ExternalSessionRef: FakeRedirectSession}, nil
}

// FakeRedirectSettings returns the `settings` JSON of an instance with the address of the IdP.
func FakeRedirectSettings(authorizeURL string, usePost bool) json.RawMessage {
	b, err := json.Marshal(fakeRedirectSettings{AuthorizeURL: authorizeURL, UsePost: usePost})
	if err != nil {
		panic(err)
	}
	return b
}
