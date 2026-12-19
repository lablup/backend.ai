package authplugintest

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// IdPUser is an account of the FakeIdP.
type IdPUser struct {
	Sub           string
	Username      string
	Email         string
	EmailVerified bool
	Name          string
}

type idpGrant struct {
	user        IdPUser
	clientID    string
	redirectURI string
	nonce       string
	challenge   string
	sid         string
}

// FakeIdP is an OpenID Provider and OAuth2 server on an httptest server: the discovery document,
// the keys, the token endpoint (the authorization code with PKCE and the refresh token), the
// user info endpoint and an end session endpoint. The browser step is Authorize.
type FakeIdP struct {
	Server       *httptest.Server
	Issuer       string
	ClientID     string
	ClientSecret string

	clock *FixedClock
	key   *rsa.PrivateKey
	kid   string

	mu      sync.Mutex
	grants  map[string]idpGrant
	tokens  map[string]IdPUser
	revoked map[string]bool
	serial  int
	// Nonce, when set, replaces the nonce of the ID tokens it issues.
	Nonce string
	// ExpiredIDToken makes the ID tokens it issues expire an hour before the clock of the test.
	ExpiredIDToken bool
	// IDTokenSigner, when set, signs the ID tokens in place of this IdP: the signature is of a key
	// the JWKS of this IdP does not hold.
	IDTokenSigner *FakeIdP
	// NoRefreshToken makes the token endpoint issue no refresh token.
	NoRefreshToken bool
	// OmitIAT leaves `iat` out of the ID tokens, and NotBefore (when not zero) sets their `nbf`.
	OmitIAT   bool
	NotBefore time.Time
	// ACR, when set, is the `acr` claim of the ID tokens it issues.
	ACR string
	// KeysDown makes the JWKS endpoint answer 503.
	KeysDown bool

	hits map[string]int
}

// Hits is how many requests the path got.
func (p *FakeIdP) Hits(path string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hits[path]
}

func (p *FakeIdP) count(path string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hits[path]++
}

func (p *FakeIdP) keysDown() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.KeysDown
}

// SetKeysDown turns the failure of the JWKS endpoint on or off.
func (p *FakeIdP) SetKeysDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.KeysDown = down
}

// NewFakeIdP starts an IdP of the client `client`/`secret`. Its times follow clock.
func NewFakeIdP(t *testing.T, clock *FixedClock, clientID, clientSecret string) *FakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &FakeIdP{
		ClientID: clientID, ClientSecret: clientSecret, clock: clock, key: key, kid: "key-1",
		grants: map[string]idpGrant{}, tokens: map[string]IdPUser{}, revoked: map[string]bool{}, hits: map[string]int{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("/jwks", p.jwks)
	mux.HandleFunc("/token", p.token)
	mux.HandleFunc("/userinfo", p.userinfo)
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Server.Close)
	p.Issuer = p.Server.URL
	return p
}

// Client is the HTTP client of the IdP server.
func (p *FakeIdP) Client() *http.Client { return p.Server.Client() }

// AuthorizationURL, TokenURL, and UserinfoURL are the addresses of the endpoints.
func (p *FakeIdP) AuthorizationURL() string { return p.Server.URL + "/authorize" }
func (p *FakeIdP) TokenURL() string         { return p.Server.URL + "/token" }
func (p *FakeIdP) UserinfoURL() string      { return p.Server.URL + "/userinfo" }

// Revoke makes the refresh tokens of the user answer `invalid_grant`.
func (p *FakeIdP) Revoke(sub string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.revoked[sub] = true
}

// Authorize is the browser of the user at the IdP: it reads the authorization request of the
// redirect, signs the user in and returns the parameters of the callback (code, state).
func (p *FakeIdP) Authorize(t *testing.T, authURL string, user IdPUser) url.Values {
	t.Helper()
	u, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != p.ClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" {
		t.Fatalf("the authorization request is not accepted: %v", q)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.serial++
	code := "code-" + string(rune('a'+p.serial))
	p.grants[code] = idpGrant{
		user: user, clientID: q.Get("client_id"), redirectURI: q.Get("redirect_uri"), nonce: q.Get("nonce"),
		challenge: q.Get("code_challenge"), sid: "sid-" + user.Sub,
	}
	return url.Values{"code": {code}, "state": {q.Get("state")}}
}

// LogoutToken is a logout token of the IdP for the subject and the session (OpenID Connect
// Back-Channel Logout 1.0).
func (p *FakeIdP) LogoutToken(sub, sid, jti string) string {
	claims := map[string]json.RawMessage{
		"iss": raw(p.Issuer), "aud": raw(p.ClientID), "iat": raw(p.clock.Now().Unix()), "jti": raw(jti),
		"events": raw(map[string]map[string]string{"http://schemas.openid.net/event/backchannel-logout": {}}),
	}
	if sub != "" {
		claims["sub"] = raw(sub)
	}
	if sid != "" {
		claims["sid"] = raw(sid)
	}
	return p.sign(claims)
}

// SignedClaims signs claims as the IdP does, for a token the test makes by hand.
func (p *FakeIdP) SignedClaims(claims map[string]json.RawMessage) string { return p.sign(claims) }

func raw[T any](v T) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func (p *FakeIdP) sign(claims map[string]json.RawMessage) string {
	header := base64.RawURLEncoding.EncodeToString(raw(map[string]string{"alg": "RS256", "kid": p.kid, "typ": "JWT"}))
	payload := base64.RawURLEncoding.EncodeToString(raw(claims))
	signed := header + "." + payload
	sum := sha256.Sum256([]byte(signed))
	sig, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	if err != nil {
		panic(err)
	}
	return signed + "." + base64.RawURLEncoding.EncodeToString(sig)
}

func (p *FakeIdP) idToken(g idpGrant) string {
	now := p.clock.Now()
	exp := now.Add(time.Hour)
	if p.ExpiredIDToken {
		exp = now.Add(-time.Hour)
	}
	nonce := g.nonce
	if p.Nonce != "" {
		nonce = p.Nonce
	}
	signer := p
	if p.IDTokenSigner != nil {
		signer = p.IDTokenSigner
	}
	claims := map[string]json.RawMessage{
		"iss": raw(p.Issuer), "aud": raw(g.clientID), "sub": raw(g.user.Sub), "iat": raw(now.Add(-time.Minute).Unix()), "exp": raw(exp.Unix()),
		"nonce": raw(nonce), "sid": raw(g.sid), "email": raw(g.user.Email), "email_verified": raw(g.user.EmailVerified),
		"preferred_username": raw(g.user.Username), "name": raw(g.user.Name),
	}
	if p.ACR != "" {
		claims["acr"] = raw(p.ACR)
	}
	if p.OmitIAT {
		delete(claims, "iat")
	}
	if !p.NotBefore.IsZero() {
		claims["nbf"] = raw(p.NotBefore.Unix())
	}
	return signer.sign(claims)
}

func writeJSON(w http.ResponseWriter, status int, v json.RawMessage) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(v)
}

func (p *FakeIdP) discovery(w http.ResponseWriter, _ *http.Request) {
	p.count("/.well-known/openid-configuration")
	writeJSON(w, http.StatusOK, raw(map[string]string{
		"issuer": p.Issuer, "authorization_endpoint": p.AuthorizationURL(), "token_endpoint": p.TokenURL(),
		"jwks_uri": p.Server.URL + "/jwks", "end_session_endpoint": p.Server.URL + "/logout",
	}))
}

func (p *FakeIdP) jwks(w http.ResponseWriter, _ *http.Request) {
	p.count("/jwks")
	if p.keysDown() {
		http.Error(w, "down", http.StatusServiceUnavailable)
		return
	}
	n := base64.RawURLEncoding.EncodeToString(p.key.N.Bytes())
	writeJSON(w, http.StatusOK, raw(map[string][]map[string]string{"keys": {{"kty": "RSA", "kid": p.kid, "use": "sig", "alg": "RS256", "n": n, "e": "AQAB"}}}))
}

func oauthError(w http.ResponseWriter, code string) {
	writeJSON(w, http.StatusBadRequest, raw(map[string]string{"error": code}))
}

func (p *FakeIdP) clientOK(r *http.Request) bool {
	id, secret, ok := r.BasicAuth()
	if !ok {
		return r.PostForm.Get("client_id") == p.ClientID && p.ClientSecret == ""
	}
	return id == p.ClientID && secret == p.ClientSecret
}

func (p *FakeIdP) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil || !p.clientOK(r) {
		oauthError(w, "invalid_client")
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var g idpGrant
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		code := r.PostForm.Get("code")
		var ok bool
		g, ok = p.grants[code]
		delete(p.grants, code)
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if !ok || g.redirectURI != r.PostForm.Get("redirect_uri") || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
			oauthError(w, "invalid_grant")
			return
		}
	case "refresh_token":
		user, ok := p.tokens[r.PostForm.Get("refresh_token")]
		if !ok || p.revoked[user.Sub] {
			oauthError(w, "invalid_grant")
			return
		}
		g = idpGrant{user: user, clientID: p.ClientID, sid: "sid-" + user.Sub}
	default:
		oauthError(w, "unsupported_grant_type")
		return
	}
	access := "at-" + g.user.Sub
	p.tokens[access] = g.user
	resp := map[string]string{"access_token": access, "token_type": "Bearer", "id_token": p.idToken(g)}
	if !p.NoRefreshToken {
		p.serial++
		refresh := "rt-" + g.user.Sub + "-" + string(rune('a'+p.serial))
		p.tokens[refresh] = g.user
		resp["refresh_token"] = refresh
	}
	writeJSON(w, http.StatusOK, raw(resp))
}

func (p *FakeIdP) userinfo(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	user, ok := p.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	writeJSON(w, http.StatusOK, raw(map[string]json.RawMessage{
		"sub": raw(user.Sub), "preferred_username": raw(user.Username), "email": raw(user.Email),
		"email_verified": raw(user.EmailVerified), "name": raw(user.Name),
	}))
}
