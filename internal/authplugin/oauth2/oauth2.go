package oauth2

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/oauthkit"
)

// The names of the fields of the user info answer when the instance names none.
const (
	DefaultSubjectField  = "sub"
	DefaultUsernameField = "preferred_username"
	DefaultEmailField    = "email"
	DefaultVerifiedField = "email_verified"
	DefaultNameField     = "name"
)

// Config is the configuration of one instance.
type Config struct {
	// Issuer is the issuer of the Assertion: it names the provider the subject belongs to.
	Issuer           string
	AuthorizationURL string
	TokenURL         string
	UserinfoURL      string
	ClientID         string
	// ClientSecret is empty for a public client.
	ClientSecret string
	Scopes       []string
	// The fields of the user info answer. An empty name is the default of the Default constants.
	SubjectField, UsernameField, EmailField, VerifiedField, NameField string
	// AllowInsecureHTTP lets the three addresses be http addresses. It is for a provider of a
	// local setup; the default takes https only.
	AllowInsecureHTTP bool
}

type carry struct {
	Verifier string `json:"verifier"`
}

type method struct {
	env authplugin.Env
	cfg Config
}

// NewMethod returns the method of the instance. It opens no connection.
func NewMethod(env authplugin.Env, cfg Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return nil, fmt.Errorf("oauth2: the issuer and the client id are required")
	}
	for name, u := range map[string]string{"authorization_url": cfg.AuthorizationURL, "token_url": cfg.TokenURL, "userinfo_url": cfg.UserinfoURL} {
		if err := oauthkit.CheckEndpoint(name, u, cfg.AllowInsecureHTTP); err != nil {
			return nil, fmt.Errorf("oauth2: %w", err)
		}
	}
	cfg.SubjectField = orDefault(cfg.SubjectField, DefaultSubjectField)
	cfg.UsernameField = orDefault(cfg.UsernameField, DefaultUsernameField)
	cfg.EmailField = orDefault(cfg.EmailField, DefaultEmailField)
	cfg.VerifiedField = orDefault(cfg.VerifiedField, DefaultVerifiedField)
	cfg.NameField = orDefault(cfg.NameField, DefaultNameField)
	return &method{env: env, cfg: cfg}, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func (m *method) client() oauthkit.Client {
	return oauthkit.Client{HTTP: m.env.HTTPClient, TokenURL: m.cfg.TokenURL, ClientID: m.cfg.ClientID, ClientSecret: m.cfg.ClientSecret}
}

// Check asks the token endpoint with a code that cannot be valid: an answer that refuses the code
// and not the client shows the endpoint, the id and the secret of the instance are right.
func (m *method) Check(ctx context.Context) error { return m.client().Probe(ctx) }

// Begin makes the authorization request: the code verifier goes to Carry.
func (m *method) Begin(_ context.Context, req authplugin.BeginRequest) (authplugin.Redirect, error) {
	pkce, err := oauthkit.NewPKCE(m.env.Rand)
	if err != nil {
		return authplugin.Redirect{}, err
	}
	state, err := json.Marshal(carry{Verifier: pkce.Verifier})
	if err != nil {
		return authplugin.Redirect{}, err
	}
	target, err := url.Parse(m.cfg.AuthorizationURL)
	if err != nil {
		return authplugin.Redirect{}, err
	}
	q := target.Query()
	q.Set("response_type", "code")
	q.Set("client_id", m.cfg.ClientID)
	q.Set("redirect_uri", req.CallbackURL)
	if len(m.cfg.Scopes) > 0 {
		q.Set("scope", strings.Join(m.cfg.Scopes, " "))
	}
	q.Set("state", req.State)
	q.Set("code_challenge", pkce.Challenge)
	q.Set("code_challenge_method", "S256")
	target.RawQuery = q.Encode()
	return authplugin.Redirect{URL: target.String(), Carry: state}, nil
}

func idpError(code string) error {
	switch code {
	case "access_denied", "unauthorized_client":
		return &authplugin.Rejected{Reason: code}
	case "server_error", "temporarily_unavailable":
		return fmt.Errorf("%w: the provider reported %s", authplugin.ErrUnavailable, code)
	}
	return fmt.Errorf("%w: the provider reported %s", authplugin.ErrInvalidCredentials, code)
}

// HandleCallback trades the code for an access token and reads the identity at the user info
// endpoint with it.
func (m *method) HandleCallback(ctx context.Context, req authplugin.CallbackRequest) (authplugin.Assertion, error) {
	params := req.Query
	if req.Method == http.MethodPost {
		params = req.Form
	}
	if code := params.Get("error"); code != "" {
		return authplugin.Assertion{}, idpError(code)
	}
	var c carry
	code := params.Get("code")
	if code == "" || json.Unmarshal(req.Carry, &c) != nil || c.Verifier == "" {
		return authplugin.Assertion{}, fmt.Errorf("%w: the callback has no code", authplugin.ErrInvalidCredentials)
	}
	tok, err := m.client().ExchangeCode(ctx, oauthkit.CodeGrant{Code: code, RedirectURI: req.CallbackURL, Verifier: c.Verifier})
	if err != nil {
		return authplugin.Assertion{}, err
	}
	if tok.AccessToken == "" {
		return authplugin.Assertion{}, fmt.Errorf("%w: the token response has no access token", authplugin.ErrInvalidCredentials)
	}
	data, err := oauthkit.GetJSON(ctx, m.env.HTTPClient, m.cfg.UserinfoURL, tok.AccessToken)
	if err != nil {
		return authplugin.Assertion{}, err
	}
	var info map[string]json.RawMessage
	if err := json.Unmarshal(data, &info); err != nil || info == nil {
		return authplugin.Assertion{}, fmt.Errorf("%w: the user info is not a JSON object", authplugin.ErrInvalidCredentials)
	}
	subject := scalar(info[m.cfg.SubjectField])
	if subject == "" {
		return authplugin.Assertion{}, fmt.Errorf("%w: the user info has no %q", authplugin.ErrInvalidCredentials, m.cfg.SubjectField)
	}
	var verified bool
	_ = json.Unmarshal(info[m.cfg.VerifiedField], &verified)
	return authplugin.Assertion{
		Issuer:  m.cfg.Issuer,
		Subject: subject,
		Profile: authplugin.Profile{
			Username: scalar(info[m.cfg.UsernameField]), Email: scalar(info[m.cfg.EmailField]), EmailVerified: verified, FullName: scalar(info[m.cfg.NameField]),
		},
		Claims: info,
	}, nil
}

// scalar returns a JSON string or number as text, empty for any other value. A provider that
// has numeric ids (GitHub) gives its subject as a number.
func scalar(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		return n.String()
	}
	return ""
}
