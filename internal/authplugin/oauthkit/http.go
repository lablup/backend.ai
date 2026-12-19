package oauthkit

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// maxBody is the most a response is read to: the documents of an IdP are small.
const maxBody = 1 << 20

// GetJSON GETs a JSON document. A non-empty bearer is sent as the `Authorization` header and a
// 401 or a 403 then is ErrInvalidCredentials (the access token does not verify); any other
// failure is ErrUnavailable.
func GetJSON(ctx context.Context, hc *http.Client, rawURL, bearer string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: build the request: %w", authplugin.ErrUnavailable, err)
	}
	req.Header.Set("Accept", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := do(hc, req)
	if err != nil {
		return nil, err
	}
	if resp.status >= 200 && resp.status < 300 {
		return resp.body, nil
	}
	if bearer != "" && (resp.status == http.StatusUnauthorized || resp.status == http.StatusForbidden) {
		return nil, fmt.Errorf("%w: the IdP refused the access token (%d)", authplugin.ErrInvalidCredentials, resp.status)
	}
	return nil, fmt.Errorf("%w: GET answered %d", authplugin.ErrUnavailable, resp.status)
}

// answer is the body and the status code of a response.
type answer struct {
	body   []byte
	status int
}

// do sends req and reads the body. A failure to reach the server is ErrUnavailable.
func do(hc *http.Client, req *http.Request) (answer, error) {
	resp, err := hc.Do(req)
	if err != nil {
		// The error of the client holds the address and no secret of the request.
		return answer{}, fmt.Errorf("%w: %w", authplugin.ErrUnavailable, err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return answer{}, fmt.Errorf("%w: read the response: %w", authplugin.ErrUnavailable, err)
	}
	return answer{body: body, status: resp.StatusCode}, nil
}

// Client calls the token endpoint of an authorization server as a registered client.
type Client struct {
	HTTP     *http.Client
	TokenURL string
	ClientID string
	// ClientSecret is empty for a public client, which sends the client id in the form.
	ClientSecret string
}

// Token is what the token endpoint issued.
type Token struct {
	AccessToken  string
	RefreshToken string
	IDToken      string
}

// CodeGrant is the input of ExchangeCode.
type CodeGrant struct {
	Code        string
	RedirectURI string
	Verifier    string
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
	Error        string `json:"error"`
}

// ExchangeCode trades the authorization code for the tokens. A code the server refuses is
// ErrInvalidCredentials; a refusal of the client itself (the id or the secret of the instance
// is wrong) and a failure of the server are ErrUnavailable.
func (c Client) ExchangeCode(ctx context.Context, g CodeGrant) (Token, error) {
	form := url.Values{
		"grant_type": {"authorization_code"}, "code": {g.Code}, "redirect_uri": {g.RedirectURI}, "code_verifier": {g.Verifier},
	}
	got, err := c.post(ctx, form)
	if err != nil {
		return Token{}, err
	}
	switch got.code {
	case "":
		return got.token, nil
	case "invalid_grant", "invalid_request":
		return Token{}, fmt.Errorf("%w: the token endpoint refused the code (%s)", authplugin.ErrInvalidCredentials, got.code)
	}
	return Token{}, fmt.Errorf("%w: the token endpoint refused the request (%s)", authplugin.ErrUnavailable, got.code)
}

// Refresh trades a refresh token for new tokens. `invalid_grant` is ErrRevoked: the server no
// longer accepts the account or the token.
func (c Client) Refresh(ctx context.Context, refreshToken string) (Token, error) {
	got, err := c.post(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refreshToken}})
	if err != nil {
		return Token{}, err
	}
	switch got.code {
	case "":
		return got.token, nil
	case "invalid_grant":
		return Token{}, fmt.Errorf("%w: the token endpoint refused the refresh token", authplugin.ErrRevoked)
	}
	return Token{}, fmt.Errorf("%w: the token endpoint refused the request (%s)", authplugin.ErrUnavailable, got.code)
}

// posted is the answer of the token endpoint: the token, or the `error` code of a refusal in the
// JSON of a 4xx answer.
type posted struct {
	token Token
	code  string
}

// post sends the form. The error is a failure to reach the server or an answer that is not a token.
func (c Client) post(ctx context.Context, form url.Values) (posted, error) {
	if c.ClientSecret == "" {
		form.Set("client_id", c.ClientID)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return posted{}, fmt.Errorf("%w: build the request: %w", authplugin.ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	if c.ClientSecret != "" {
		req.SetBasicAuth(url.QueryEscape(c.ClientID), url.QueryEscape(c.ClientSecret))
	}
	resp, err := do(c.HTTP, req)
	if err != nil {
		return posted{}, err
	}
	status := resp.status
	var tr tokenResponse
	jsonErr := json.Unmarshal(resp.body, &tr)
	switch {
	case status >= 500 || status == http.StatusTooManyRequests:
		return posted{}, fmt.Errorf("%w: the token endpoint answered %d", authplugin.ErrUnavailable, status)
	case status >= 400:
		if jsonErr != nil || tr.Error == "" {
			return posted{}, fmt.Errorf("%w: the token endpoint answered %d", authplugin.ErrUnavailable, status)
		}
		return posted{code: tr.Error}, nil
	case status < 200 || status >= 300 || jsonErr != nil || tr.AccessToken == "" && tr.IDToken == "":
		return posted{}, fmt.Errorf("%w: the token endpoint answered no token (%d)", authplugin.ErrUnavailable, status)
	}
	return posted{token: Token{AccessToken: tr.AccessToken, RefreshToken: tr.RefreshToken, IDToken: tr.IDToken}}, nil
}

// Probe checks that the token endpoint answers and knows the client: it sends a code that cannot
// be valid, and a refusal of the code is the answer of a working endpoint. It writes nothing at
// the server. A refusal of the client (`invalid_client`, `unauthorized_client`) and a failure to
// reach the endpoint are ErrUnavailable.
func (c Client) Probe(ctx context.Context) error {
	got, err := c.post(ctx, url.Values{
		"grant_type": {"authorization_code"}, "code": {"bai-connection-check"}, "redirect_uri": {"https://invalid.example/"}, "code_verifier": {strings.Repeat("a", 43)},
	})
	if err != nil {
		return err
	}
	switch got.code {
	case "invalid_client", "unauthorized_client":
		return fmt.Errorf("%w: the token endpoint refused the client of the instance (%s)", authplugin.ErrUnavailable, got.code)
	}
	return nil
}
