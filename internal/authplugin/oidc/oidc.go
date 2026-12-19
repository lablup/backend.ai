package oidc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/oauthkit"
)

// The response modes of the authorization request.
const (
	ResponseModeQuery    = "query"
	ResponseModeFormPost = "form_post"
)

// DefaultScopes are asked when the instance names none.
func DefaultScopes() []string { return []string{"openid", "profile", "email"} }

// DefaultUsernameClaim is the claim the username comes from when the instance names none.
const DefaultUsernameClaim = "preferred_username"

const (
	// clockSkew is how far the clock of the IdP may differ from ours.
	clockSkew = time.Minute
	// discoveryTTL is how long a discovery document is used, and staleDiscovery how long the last
	// one is used when fetching a new one fails.
	discoveryTTL   = time.Hour
	staleDiscovery = 24 * time.Hour
	// logoutTokenMaxAge is the oldest `iat` of a logout token that is accepted.
	logoutTokenMaxAge = 10 * time.Minute
	nonceBytes        = 16
	// backchannelEvent is the member of `events` that marks a logout token.
	backchannelEvent = "http://schemas.openid.net/event/backchannel-logout"
)

// Config is the configuration of one instance.
type Config struct {
	// Issuer is the issuer identifier of the IdP, the address its discovery document is below.
	Issuer   string
	ClientID string
	// ClientSecret is empty for a public client.
	ClientSecret string
	// Scopes are the scopes asked. It must hold `openid`.
	Scopes []string
	// ResponseMode is ResponseModeQuery or ResponseModeFormPost; empty is the query.
	ResponseMode string
	// UsernameClaim is the claim of the username; empty is DefaultUsernameClaim.
	UsernameClaim string
	// AllowInsecureHTTP lets the issuer and the endpoints of its discovery document be http
	// addresses. It is for an IdP of a local setup; the default takes https only.
	AllowInsecureHTTP bool
}

type discovery struct {
	Issuer                string `json:"issuer"`
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	JWKSURI               string `json:"jwks_uri"`
	EndSessionEndpoint    string `json:"end_session_endpoint"`
}

type carry struct {
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
}

type method struct {
	env authplugin.Env
	cfg Config

	flight oauthkit.Flight

	// mu guards the discovery document and its key set; no call to the IdP holds it.
	mu    sync.Mutex
	doc   discovery
	docAt time.Time
	keys  *oauthkit.KeySet

	// seenMu guards seenJTI, which is kept in the memory of this process.
	seenMu  sync.Mutex
	seenJTI map[string]time.Time
}

// NewMethod returns the method of the instance. It opens no connection.
func NewMethod(env authplugin.Env, cfg Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	if cfg.Issuer == "" || cfg.ClientID == "" {
		return nil, fmt.Errorf("oidc: the issuer and the client id are required")
	}
	if err := oauthkit.CheckEndpoint("the issuer", cfg.Issuer, cfg.AllowInsecureHTTP); err != nil {
		return nil, fmt.Errorf("oidc: %w", err)
	}
	if !slices.Contains(cfg.Scopes, "openid") {
		return nil, fmt.Errorf("oidc: the scopes must hold openid")
	}
	if cfg.ResponseMode != "" && cfg.ResponseMode != ResponseModeQuery && cfg.ResponseMode != ResponseModeFormPost {
		return nil, fmt.Errorf("oidc: the response mode %q is not %s or %s", cfg.ResponseMode, ResponseModeQuery, ResponseModeFormPost)
	}
	if cfg.UsernameClaim == "" {
		cfg.UsernameClaim = DefaultUsernameClaim
	}
	return &method{env: env, cfg: cfg, seenJTI: map[string]time.Time{}}, nil
}

func (m *method) client(doc discovery) oauthkit.Client {
	return oauthkit.Client{HTTP: m.env.HTTPClient, TokenURL: doc.TokenEndpoint, ClientID: m.cfg.ClientID, ClientSecret: m.cfg.ClientSecret}
}

// discovered is the discovery document and the key set of its JWKS.
type discovered struct {
	doc  discovery
	keys *oauthkit.KeySet
}

// discover returns the discovery document, fetched when there is none or it is old (or force). A
// fetch that fails leaves the last document in use for staleDiscovery, unless force.
func (m *method) discover(ctx context.Context, force bool) (discovered, error) {
	cur, at := m.current()
	if !force && cur.keys != nil && m.env.Clock.Now().Sub(at) < discoveryTTL {
		return cur, nil
	}
	if err := m.flight.Do(ctx, m.fetchDiscovery); err != nil {
		if !force && cur.keys != nil && m.env.Clock.Now().Sub(at) < staleDiscovery {
			return cur, nil
		}
		return discovered{}, err
	}
	got, _ := m.current()
	return got, nil
}

func (m *method) current() (discovered, time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return discovered{doc: m.doc, keys: m.keys}, m.docAt
}

// fetchDiscovery reads the discovery document and keeps it with the key set of its jwks_uri. The
// key set stays when the address of the keys does not change, so its cache outlives the document.
func (m *method) fetchDiscovery(ctx context.Context) error {
	data, err := oauthkit.GetJSON(ctx, m.env.HTTPClient, strings.TrimSuffix(m.cfg.Issuer, "/")+"/.well-known/openid-configuration", "")
	if err != nil {
		return err
	}
	var doc discovery
	if err := json.Unmarshal(data, &doc); err != nil {
		return fmt.Errorf("%w: the discovery document is not valid JSON", authplugin.ErrUnavailable)
	}
	if doc.Issuer != m.cfg.Issuer {
		return fmt.Errorf("%w: the issuer of the discovery document is not the issuer of the instance", authplugin.ErrUnavailable)
	}
	if doc.AuthorizationEndpoint == "" || doc.TokenEndpoint == "" || doc.JWKSURI == "" {
		return fmt.Errorf("%w: the discovery document lacks an endpoint", authplugin.ErrUnavailable)
	}
	for name, raw := range map[string]string{
		"authorization_endpoint": doc.AuthorizationEndpoint, "token_endpoint": doc.TokenEndpoint, "jwks_uri": doc.JWKSURI,
	} {
		if err := oauthkit.CheckEndpoint(name, raw, m.cfg.AllowInsecureHTTP); err != nil {
			return fmt.Errorf("%w: the discovery document: %w", authplugin.ErrUnavailable, err)
		}
	}
	if doc.EndSessionEndpoint != "" {
		if err := oauthkit.CheckEndpoint("end_session_endpoint", doc.EndSessionEndpoint, m.cfg.AllowInsecureHTTP); err != nil {
			return fmt.Errorf("%w: the discovery document: %w", authplugin.ErrUnavailable, err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.keys == nil || m.doc.JWKSURI != doc.JWKSURI {
		m.keys = oauthkit.NewKeySet(m.env.HTTPClient, doc.JWKSURI, m.env.Clock)
	}
	m.doc, m.docAt = doc, m.env.Clock.Now()
	return nil
}

// Check reads the discovery document and the keys of the IdP.
func (m *method) Check(ctx context.Context) error {
	d, err := m.discover(ctx, true)
	if err != nil {
		return err
	}
	return d.keys.Refresh(ctx)
}

// Begin makes the authorization request: the nonce and the code verifier go to Carry.
func (m *method) Begin(ctx context.Context, req authplugin.BeginRequest) (authplugin.Redirect, error) {
	d, err := m.discover(ctx, false)
	if err != nil {
		return authplugin.Redirect{}, err
	}
	doc := d.doc
	nonce, err := oauthkit.RandomString(m.env.Rand, nonceBytes)
	if err != nil {
		return authplugin.Redirect{}, err
	}
	pkce, err := oauthkit.NewPKCE(m.env.Rand)
	if err != nil {
		return authplugin.Redirect{}, err
	}
	state, err := json.Marshal(carry{Nonce: nonce, Verifier: pkce.Verifier})
	if err != nil {
		return authplugin.Redirect{}, err
	}
	target, err := url.Parse(doc.AuthorizationEndpoint)
	if err != nil {
		return authplugin.Redirect{}, fmt.Errorf("%w: the authorization endpoint is not an address", authplugin.ErrUnavailable)
	}
	q := target.Query()
	q.Set("response_type", "code")
	q.Set("client_id", m.cfg.ClientID)
	q.Set("redirect_uri", req.CallbackURL)
	q.Set("scope", strings.Join(m.cfg.Scopes, " "))
	q.Set("state", req.State)
	q.Set("nonce", nonce)
	q.Set("code_challenge", pkce.Challenge)
	q.Set("code_challenge_method", "S256")
	if m.cfg.ResponseMode == ResponseModeFormPost {
		q.Set("response_mode", ResponseModeFormPost)
	}
	target.RawQuery = q.Encode()
	return authplugin.Redirect{URL: target.String(), Carry: state}, nil
}

// idpError maps the `error` an IdP reports in the callback to the contract error.
func idpError(code string) error {
	switch code {
	case "access_denied", "unauthorized_client", "consent_required", "login_required", "interaction_required", "account_selection_required":
		return &authplugin.Rejected{Reason: code}
	case "server_error", "temporarily_unavailable":
		return fmt.Errorf("%w: the IdP reported %s", authplugin.ErrUnavailable, code)
	}
	return fmt.Errorf("%w: the IdP reported %s", authplugin.ErrInvalidCredentials, code)
}

// HandleCallback verifies the callback: it trades the code, and checks the signature, the
// issuer, the audience, the expiry and the nonce of the ID token.
func (m *method) HandleCallback(ctx context.Context, req authplugin.CallbackRequest) (authplugin.Assertion, error) {
	params := req.Query
	if req.Method == http.MethodPost {
		params = req.Form
	}
	if code := params.Get("error"); code != "" {
		return authplugin.Assertion{}, idpError(code)
	}
	if iss := params.Get("iss"); iss != "" && iss != m.cfg.Issuer {
		return authplugin.Assertion{}, fmt.Errorf("%w: the callback names another issuer", authplugin.ErrInvalidCredentials)
	}
	code := params.Get("code")
	var c carry
	if code == "" || json.Unmarshal(req.Carry, &c) != nil || c.Nonce == "" || c.Verifier == "" {
		return authplugin.Assertion{}, fmt.Errorf("%w: the callback has no code", authplugin.ErrInvalidCredentials)
	}
	d, err := m.discover(ctx, false)
	if err != nil {
		return authplugin.Assertion{}, err
	}
	doc, keys := d.doc, d.keys
	tok, err := m.client(doc).ExchangeCode(ctx, oauthkit.CodeGrant{Code: code, RedirectURI: req.CallbackURL, Verifier: c.Verifier})
	if err != nil {
		return authplugin.Assertion{}, err
	}
	if tok.IDToken == "" {
		return authplugin.Assertion{}, fmt.Errorf("%w: the token response has no ID token", authplugin.ErrInvalidCredentials)
	}
	id, err := m.verifyIDToken(ctx, keys, doc, tok.IDToken)
	if err != nil {
		return authplugin.Assertion{}, err
	}
	if id.Str("nonce") != c.Nonce {
		return authplugin.Assertion{}, fmt.Errorf("%w: the nonce of the ID token is not the one of this login", authplugin.ErrInvalidCredentials)
	}
	return m.assertion(id, tok), nil
}

// verifyIDToken checks the signature, the issuer, the audience, the expiry and the subject of an
// ID token; the nonce is the caller's.
func (m *method) verifyIDToken(ctx context.Context, keys *oauthkit.KeySet, doc discovery, raw string) (oauthkit.JWT, error) {
	id, err := oauthkit.ParseJWT(raw)
	if err != nil {
		return oauthkit.JWT{}, err
	}
	if err := keys.Verify(ctx, id); err != nil {
		return oauthkit.JWT{}, err
	}
	if id.Str("iss") != doc.Issuer {
		return oauthkit.JWT{}, fmt.Errorf("%w: the ID token has another issuer", authplugin.ErrInvalidCredentials)
	}
	aud := id.Audience()
	if !slices.Contains(aud, m.cfg.ClientID) || (len(aud) > 1 && id.Str("azp") != m.cfg.ClientID) {
		return oauthkit.JWT{}, fmt.Errorf("%w: the ID token is not for this client", authplugin.ErrInvalidCredentials)
	}
	now := m.env.Clock.Now()
	exp, ok := id.Time("exp")
	if !ok || !now.Before(exp.Add(clockSkew)) {
		return oauthkit.JWT{}, fmt.Errorf("%w: the ID token has expired", authplugin.ErrInvalidCredentials)
	}
	if iat, ok := id.Time("iat"); !ok || iat.After(now.Add(clockSkew)) {
		return oauthkit.JWT{}, fmt.Errorf("%w: the ID token has no issue time or is issued in the future", authplugin.ErrInvalidCredentials)
	}
	if nbf, ok := id.Time("nbf"); ok && nbf.After(now.Add(clockSkew)) {
		return oauthkit.JWT{}, fmt.Errorf("%w: the ID token is not valid yet", authplugin.ErrInvalidCredentials)
	}
	if id.Str("sub") == "" {
		return oauthkit.JWT{}, fmt.Errorf("%w: the ID token has no subject", authplugin.ErrInvalidCredentials)
	}
	return id, nil
}

func (m *method) assertion(id oauthkit.JWT, tok oauthkit.Token) authplugin.Assertion {
	var verified bool
	if raw, ok := id.Claims["email_verified"]; ok {
		_ = json.Unmarshal(raw, &verified)
	}
	return authplugin.Assertion{
		Issuer:  id.Str("iss"),
		Subject: id.Str("sub"),
		Profile: authplugin.Profile{
			Username: id.Str(m.cfg.UsernameClaim), Email: id.Str("email"), EmailVerified: verified, FullName: id.Str("name"),
		},
		Claims:             id.Claims,
		ACR:                id.Str("acr"),
		ExternalSessionRef: id.Str("sid"),
		RefreshToken:       tok.RefreshToken,
		IDToken:            tok.IDToken,
	}
}

// Refresh asks the IdP for new tokens with the refresh token of the identity. The IdP that no
// longer accepts the token (the account is blocked or deleted) is ErrRevoked.
func (m *method) Refresh(ctx context.Context, s authplugin.Session) (authplugin.Refreshed, error) {
	if s.RefreshToken == "" {
		return authplugin.Refreshed{}, authplugin.ErrUndecided
	}
	d, err := m.discover(ctx, false)
	if err != nil {
		return authplugin.Refreshed{}, err
	}
	doc, keys := d.doc, d.keys
	tok, err := m.client(doc).Refresh(ctx, s.RefreshToken)
	if err != nil {
		return authplugin.Refreshed{}, err
	}
	if tok.IDToken != "" {
		id, err := m.verifyIDToken(ctx, keys, doc, tok.IDToken)
		if err != nil {
			return authplugin.Refreshed{}, err
		}
		if id.Str("sub") != s.Subject {
			return authplugin.Refreshed{}, fmt.Errorf("%w: the refresh gave another subject", authplugin.ErrRevoked)
		}
	}
	return authplugin.Refreshed{RefreshToken: tok.RefreshToken, IDToken: tok.IDToken}, nil
}

// LogoutURL is the end session endpoint of the IdP with the ID token as the hint. It is empty
// when the IdP has none.
func (m *method) LogoutURL(ctx context.Context, req authplugin.LogoutRequest) (string, error) {
	d, err := m.discover(ctx, false)
	if err != nil {
		return "", err
	}
	doc := d.doc
	if doc.EndSessionEndpoint == "" {
		return "", nil
	}
	target, err := url.Parse(doc.EndSessionEndpoint)
	if err != nil {
		return "", fmt.Errorf("%w: the end session endpoint is not an address", authplugin.ErrUnavailable)
	}
	q := target.Query()
	q.Set("client_id", m.cfg.ClientID)
	if req.IDToken != "" {
		q.Set("id_token_hint", req.IDToken)
	}
	if req.PostLogoutURL != "" {
		q.Set("post_logout_redirect_uri", req.PostLogoutURL)
	}
	target.RawQuery = q.Encode()
	return target.String(), nil
}

// VerifyBackchannelLogout verifies the logout token of the IdP (OpenID Connect Back-Channel
// Logout 1.0): the signature, the issuer, the audience, the event, no nonce, a subject or a
// session id, and a `jti` not seen before. The `jti` is recorded here and dropped by the Forget of
// the result when the caller could not end the sessions.
func (m *method) VerifyBackchannelLogout(ctx context.Context, req authplugin.BackchannelRequest) (authplugin.BackchannelLogout, error) {
	raw := req.Form.Get("logout_token")
	tok, err := oauthkit.ParseJWT(raw)
	if err != nil {
		return authplugin.BackchannelLogout{}, err
	}
	d, err := m.discover(ctx, false)
	if err != nil {
		return authplugin.BackchannelLogout{}, err
	}
	doc, keys := d.doc, d.keys
	if err := keys.Verify(ctx, tok); err != nil {
		return authplugin.BackchannelLogout{}, err
	}
	if err := m.checkLogoutClaims(tok, doc.Issuer); err != nil {
		return authplugin.BackchannelLogout{}, err
	}
	jti := tok.Str("jti")
	return authplugin.BackchannelLogout{
		Issuer: doc.Issuer, Subject: tok.Str("sub"), ExternalSessionRef: tok.Str("sid"),
		Forget: func() { m.forget(jti) },
	}, nil
}

func (m *method) checkLogoutClaims(tok oauthkit.JWT, issuer string) error {
	bad := func(msg string) error { return fmt.Errorf("%w: %s", authplugin.ErrInvalidCredentials, msg) }
	if tok.Str("iss") != issuer || !slices.Contains(tok.Audience(), m.cfg.ClientID) {
		return bad("the logout token is not from this issuer or for this client")
	}
	now := m.env.Clock.Now()
	iat, ok := tok.Time("iat")
	if !ok || iat.After(now.Add(clockSkew)) || now.Sub(iat) > logoutTokenMaxAge {
		return bad("the logout token is not recent")
	}
	if exp, ok := tok.Time("exp"); ok && !now.Before(exp.Add(clockSkew)) {
		return bad("the logout token has expired")
	}
	var events map[string]json.RawMessage
	if raw, ok := tok.Claims["events"]; !ok || json.Unmarshal(raw, &events) != nil {
		return bad("the logout token has no events")
	}
	if _, ok := events[backchannelEvent]; !ok || tok.Has("nonce") {
		return bad("the token is not a logout token")
	}
	if tok.Str("sub") == "" && tok.Str("sid") == "" {
		return bad("the logout token names neither a subject nor a session")
	}
	jti := tok.Str("jti")
	if jti == "" {
		return bad("the logout token has no jti")
	}
	return m.markSeen(jti, now)
}

// forget drops the jti of a logout token that was recorded.
func (m *method) forget(jti string) {
	m.seenMu.Lock()
	defer m.seenMu.Unlock()
	delete(m.seenJTI, jti)
}

// markSeen remembers the jti of a logout token for logoutTokenMaxAge. A token seen again is a
// replay.
func (m *method) markSeen(jti string, now time.Time) error {
	m.seenMu.Lock()
	defer m.seenMu.Unlock()
	for k, at := range m.seenJTI {
		if now.Sub(at) > logoutTokenMaxAge+clockSkew {
			delete(m.seenJTI, k)
		}
	}
	if _, dup := m.seenJTI[jti]; dup {
		return fmt.Errorf("%w: the logout token was used before", authplugin.ErrInvalidCredentials)
	}
	m.seenJTI[jti] = now
	return nil
}
