package webhook

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The wire format of the call.
const (
	// SignatureHeader holds SignaturePrefix and the hex HMAC-SHA256 of TimestampHeader's value, a
	// dot and the request body.
	SignatureHeader = "X-Signature"
	SignaturePrefix = "sha256="
	// TimestampHeader holds the time of the request in Unix seconds. The server of the customer
	// refuses a request whose time is too far from its own, so a captured request is not sent again.
	TimestampHeader = "X-Timestamp"
	// APIVersion is the `apiVersion` of the request.
	APIVersion = "v1"
	// Issuer is the issuer of the Assertion: the subject is the id the customer server gives.
	Issuer = "webhook"
	// maxBodyBytes bounds the answer.
	maxBodyBytes = 1 << 20
)

// The `status` of an answer.
const (
	statusAuthenticated      = "authenticated"
	statusInvalidCredentials = "invalid_credentials"
	statusRejected           = "rejected"
	statusInputRequired      = "input_required"
	maxInputFields           = 16
	maxCarryBytes            = 4096
	reasonRejectedByWebhook  = "the account is refused by the webhook"
	carryVersion             = 1
)

type request struct {
	APIVersion string            `json:"apiVersion"`
	Username   string            `json:"username"`
	Password   string            `json:"password"`
	Input      map[string]string `json:"input,omitempty"`
}

type answer struct {
	Status  string `json:"status"`
	Subject string `json:"subject"`
	Profile *struct {
		Username string `json:"username"`
		Email    string `json:"email"`
		Name     string `json:"name"`
	} `json:"profile"`
	Fields []struct {
		Name   string `json:"name"`
		Label  string `json:"label"`
		Secret bool   `json:"secret"`
	} `json:"fields"`
	Message string `json:"message"`
}

// carry is what Continue needs: the credential, sent again with the input the user gives.
type carry struct {
	V        int    `json:"v"`
	Username string `json:"u"`
	Password string `json:"p"`
}

// Configure makes the method of one instance. It opens no connection.
func (Provider) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	s, err := entityext.DecodeSettings[Settings](cfg.Settings)
	if err != nil {
		return nil, err
	}
	if errs := settingsRules(s); len(errs) > 0 {
		return nil, errs
	}
	var secret Secret
	if len(cfg.Secret) > 0 {
		if err := json.Unmarshal(cfg.Secret, &secret); err != nil {
			return nil, errors.New("the secret of the webhook instance does not decode")
		}
	}
	if errs := secretRules(secret); len(errs) > 0 {
		return nil, errs
	}
	timeout, err := s.timeout()
	if err != nil {
		return nil, err
	}
	// The call follows no redirect: a redirect would send the signed credential to another address.
	client := *env.HTTPClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &method{env: env, client: &client, url: s.URL, timeout: timeout, key: []byte(secret.SigningSecret), emailVerified: s.EmailVerified}, nil
}

type method struct {
	env     authplugin.Env
	client  *http.Client
	url     string
	timeout time.Duration
	key     []byte
	// emailVerified is Settings.EmailVerified.
	emailVerified bool
}

// Check sends an empty credential: a server that answers in the format and verifies the
// signature is reachable and configured, whatever it answers to the credential.
func (m *method) Check(ctx context.Context) error {
	_, err := m.call(ctx, request{APIVersion: APIVersion})
	return err
}

// Authenticate sends the credential.
func (m *method) Authenticate(ctx context.Context, c authplugin.Credential) (authplugin.Assertion, error) {
	if c.Username == "" || c.Password == "" {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	return m.verify(ctx, request{APIVersion: APIVersion, Username: c.Username, Password: c.Password})
}

// Continue sends the credential again with the input the user gave.
func (m *method) Continue(ctx context.Context, in authplugin.Continuation) (authplugin.Assertion, error) {
	var c carry
	if err := json.Unmarshal(in.Carry, &c); err != nil || c.V != carryVersion || c.Username == "" {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	a, err := m.verify(ctx, request{APIVersion: APIVersion, Username: c.Username, Password: c.Password, Input: in.Inputs})
	if need, ok := err.(*authplugin.InputRequired); ok && askedAgain(need, in.Inputs) {
		// The server asks for the fields it was just given: the input is wrong.
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	return a, err
}

// askedAgain reports whether every field of need is one the user has just filled in.
func askedAgain(need *authplugin.InputRequired, given map[string]string) bool {
	for _, f := range need.Fields {
		if _, ok := given[f.Name]; !ok {
			return false
		}
	}
	return true
}

// verify sends the request and turns the answer into the result of the method.
func (m *method) verify(ctx context.Context, req request) (authplugin.Assertion, error) {
	a, err := m.call(ctx, req)
	if err != nil {
		return authplugin.Assertion{}, err
	}
	switch a.Status {
	case statusAuthenticated:
		return m.assertion(a)
	case statusInputRequired:
		return authplugin.Assertion{}, m.inputRequired(req, a)
	case statusInvalidCredentials:
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	case statusRejected:
		return authplugin.Assertion{}, &authplugin.Rejected{Reason: reasonRejectedByWebhook}
	}
	return authplugin.Assertion{}, fmt.Errorf("%w: the webhook answered the status %q", authplugin.ErrUnavailable, a.Status)
}

func (m *method) assertion(a answer) (authplugin.Assertion, error) {
	if a.Subject == "" {
		return authplugin.Assertion{}, fmt.Errorf("%w: the webhook authenticated with no subject", authplugin.ErrUnavailable)
	}
	out := authplugin.Assertion{Issuer: Issuer, Subject: a.Subject}
	if p := a.Profile; p != nil {
		out.Profile = authplugin.Profile{
			Username: p.Username, Email: p.Email, FullName: p.Name,
			// The email is verified only when the instance says the server of the customer vouches for it.
			EmailVerified: m.emailVerified && p.Email != "",
		}
	}
	return out, nil
}

func (m *method) inputRequired(req request, a answer) error {
	if len(a.Fields) == 0 || len(a.Fields) > maxInputFields {
		return fmt.Errorf("%w: the webhook asked for %d input fields", authplugin.ErrUnavailable, len(a.Fields))
	}
	fields := make([]authplugin.Field, len(a.Fields))
	for i, f := range a.Fields {
		if f.Name == "" {
			return fmt.Errorf("%w: the webhook asked for a field with no name", authplugin.ErrUnavailable)
		}
		fields[i] = authplugin.Field{Name: f.Name, Label: f.Label, Secret: f.Secret}
		if f.Label == "" {
			fields[i].Label = f.Name
		}
	}
	raw, err := json.Marshal(carry{V: carryVersion, Username: req.Username, Password: req.Password})
	if err != nil || len(raw) > maxCarryBytes {
		return fmt.Errorf("%w: the credential does not fit the carry", authplugin.ErrUnavailable)
	}
	return &authplugin.InputRequired{Prompt: a.Message, Fields: fields, Carry: raw}
}

// call sends one signed request and reads the answer. The error is ErrUnavailable for a call
// that fails, an answer that is not in the format and a status that does not fit its HTTP status;
// a nil error is an answer in the format, whatever its status.
func (m *method) call(ctx context.Context, req request) (answer, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return answer{}, fmt.Errorf("encode the webhook request: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, m.url, bytes.NewReader(body))
	if err != nil {
		return answer{}, fmt.Errorf("%w: build the webhook request", authplugin.ErrUnavailable)
	}
	hreq.Header.Set("Content-Type", "application/json")
	stamp := strconv.FormatInt(m.env.Clock.Now().Unix(), 10)
	hreq.Header.Set(TimestampHeader, stamp)
	hreq.Header.Set(SignatureHeader, Sign(m.key, stamp, body))
	resp, err := m.client.Do(hreq)
	if err != nil {
		return answer{}, fmt.Errorf("%w: call the webhook: %s", authplugin.ErrUnavailable, withoutAddress(err))
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes+1))
	if err != nil || len(raw) > maxBodyBytes {
		return answer{}, fmt.Errorf("%w: read the answer of the webhook", authplugin.ErrUnavailable)
	}
	var a answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return answer{}, fmt.Errorf("%w: the answer of the webhook (HTTP %d) is not in the format", authplugin.ErrUnavailable, resp.StatusCode)
	}
	if (a.Status == statusAuthenticated || a.Status == statusInputRequired) && resp.StatusCode != http.StatusOK {
		return answer{}, fmt.Errorf("%w: the webhook answered %q with HTTP %d", authplugin.ErrUnavailable, a.Status, resp.StatusCode)
	}
	return a, nil
}

// withoutAddress is the text of a transport error without the address: the address can carry a
// secret in its query.
func withoutAddress(err error) string {
	if ue, ok := err.(*url.Error); ok {
		return ue.Err.Error()
	}
	return err.Error()
}

// Sign is the value of the signature header of a body sent at the time stamp (the value of the
// timestamp header).
func Sign(key []byte, stamp string, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(stamp))
	mac.Write([]byte("."))
	mac.Write(body)
	return SignaturePrefix + hex.EncodeToString(mac.Sum(nil))
}
