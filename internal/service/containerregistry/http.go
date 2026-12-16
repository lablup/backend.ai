package containerregistryservice

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/registryclient"
)

// maxBodyBytes limits what one answer of a registry holds.
const maxBodyBytes = 16 << 20

// maxErrorBodyBytes limits the part of a failed answer a message keeps.
const maxErrorBodyBytes = 256

// defaultTokenUser is the login name of a token credential that has none: the registries that
// take a token as a password ignore it.
const defaultTokenUser = "token"

// ErrNotFound is the answer 404 of a registry. It is returned as it is, never wrapped: compare
// with isNotFound.
var ErrNotFound = errors.New("not found")

func isNotFound(err error) bool { return err == ErrNotFound } //nolint:errorlint // returned unwrapped

// refusedError is a call the registry refuses for its login. It is returned as it is, never
// wrapped: detect with isRefused.
type refusedError struct{ msg string }

func (e *refusedError) Error() string { return e.msg }

func refused(msg string) error { return &refusedError{msg: msg} }

func isRefused(err error) bool {
	_, ok := err.(*refusedError) //nolint:errorlint // returned unwrapped
	return ok
}

// contextual adds the context to an error; the refusal and the not found stay as they are.
func contextual(err error, msg string) error {
	if isRefused(err) || isNotFound(err) {
		return err
	}
	return fmt.Errorf("%s: %w", msg, err)
}

// StatusError is an answer of a registry with a status the call does not accept.
type StatusError struct {
	Method string
	URL    string
	Status int
	Body   string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("%s %s: status %d: %s", e.Method, e.URL, e.Status, e.Body)
}

// settingsError is a target whose settings make the call impossible.
type settingsError struct{ msg string }

func (e *settingsError) Error() string { return e.msg }

func invalidSettings(msg string) error { return &settingsError{msg: msg} }

// newHTTPClient returns a client with the timeout; verify is false for a server whose
// certificate is not checked.
func newHTTPClient(o Options, verify bool) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone() //nolint:forcetypeassert // the default transport is an *http.Transport
	if !verify {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // the server of the registry is set not to be verified
	}
	return &http.Client{Transport: tr, Timeout: o.Timeout, CheckRedirect: refuseDowngrade}
}

// maxRedirects is the number of redirects a call follows, as the default policy of net/http.
const maxRedirects = 10

// refuseDowngrade follows a redirect that keeps the scheme or moves to https; a redirect from
// https to http is refused, so no header or body goes over the clear text.
func refuseDowngrade(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("stopped after %d redirects", maxRedirects)
	}
	if last := via[len(via)-1]; last.URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("the redirect to %s downgrades https", redactURL(req.URL))
	}
	return nil
}

// call is one call of the Client: a target and the HTTP client of its certificate setting.
type call struct {
	c    *Client
	t    registryclient.Target
	hc   *http.Client
	base *url.URL
	// header is the headers of the requests of the API the call is made for.
	header http.Header
}

func (c *Client) newCall(t registryclient.Target) (*call, error) {
	base, err := url.Parse(strings.TrimRight(t.URL, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return nil, invalidSettings("the address of the registry is not an http or https address")
	}
	hc := c.verified
	if !t.SSLVerify {
		hc = c.unverified
	}
	return &call{c: c, t: t, hc: hc, base: base}, nil
}

// resolve returns the address of path below the registry: path is escaped as it is, query is
// added to it.
func (k *call) resolve(path string, query url.Values) string {
	u := *k.base
	u.RawPath = ""
	u.Path = strings.TrimRight(k.base.Path, "/") + path
	u.RawQuery = query.Encode()
	return u.String()
}

// resolveEscaped is resolve for a path that holds an escaped segment (`%2F`): escaped is the
// path as it is sent.
func (k *call) resolveEscaped(escaped string, query url.Values) (string, error) {
	u, err := url.Parse(strings.TrimRight(k.base.String(), "/") + escaped)
	if err != nil {
		return "", err
	}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

// basicHeader returns the Authorization header of the basic login of the credential, and nil
// for no login.
func basicHeader(c registryclient.Credential) http.Header {
	user := c.Username
	switch c.Kind {
	case registryclient.KindBasic:
	case registryclient.KindToken:
		if user == "" {
			user = defaultTokenUser
		}
	default:
		return nil
	}
	if user == "" || c.Secret == "" {
		return nil
	}
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+c.Secret)))
	return h
}

// request is one request of a registry API.
type request struct {
	method string
	target string
	header http.Header
	body   []byte
}

func get(target string, header http.Header) request {
	return request{method: http.MethodGet, target: target, header: header}
}

// do sends the request and returns the answer. A 401 and a 403 are a refusedError, a 404 is
// ErrNotFound and any other status outside 200 to 299 is a StatusError. The caller closes the
// body of a nil error.
func (k *call) do(ctx context.Context, r request) (*http.Response, error) {
	method := r.method
	var rd io.Reader
	if r.body != nil {
		rd = bytes.NewReader(r.body)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.target, rd)
	if err != nil {
		return nil, err
	}
	for name, vals := range r.header {
		req.Header[name] = vals
	}
	resp, err := k.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, redactURL(req.URL), err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, refused(fmt.Sprintf("%s %s: status %d", method, redactURL(req.URL), resp.StatusCode))
	case http.StatusNotFound:
		return nil, ErrNotFound
	}
	text, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
	return nil, &StatusError{Method: method, URL: redactURL(req.URL), Status: resp.StatusCode, Body: strings.TrimSpace(string(text))}
}

// redactURL is the address without the user info and the query.
func redactURL(u *url.URL) string {
	c := *u
	c.User = nil
	c.RawQuery = ""
	return c.String()
}

// reply is a JSON answer with the headers of the answer.
type reply[T any] struct {
	body   T
	header http.Header
}

// getJSON reads the JSON answer of a GET.
func getJSON[T any](ctx context.Context, k *call, target string, header http.Header) (T, error) {
	r, err := getReply[T](ctx, k, target, header)
	return r.body, err
}

// getReply reads the JSON answer of a GET with its headers.
func getReply[T any](ctx context.Context, k *call, target string, header http.Header) (reply[T], error) {
	var out reply[T]
	resp, err := k.do(ctx, get(target, header))
	if err != nil {
		return out, err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBodyBytes)).Decode(&out.body); err != nil {
		return out, fmt.Errorf("GET %s: read the answer: %w", redactURL(resp.Request.URL), err)
	}
	out.header = resp.Header
	return out, nil
}

// sendOnly sends the request and reads no answer.
func (k *call) sendOnly(ctx context.Context, r request) error {
	resp, err := k.do(ctx, r)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	return nil
}

// nextLink returns the address of the `next` link of the answer, kept below the registry: only
// its path and query are used.
func (k *call) nextLink(h http.Header) (string, bool) {
	for _, line := range h.Values("Link") {
		for _, part := range strings.Split(line, ",") {
			segs := strings.Split(part, ";")
			if len(segs) < 2 {
				continue
			}
			isNext := false
			for _, s := range segs[1:] {
				s = strings.ReplaceAll(strings.TrimSpace(s), `"`, "")
				if s == "rel=next" {
					isNext = true
				}
			}
			if !isNext {
				continue
			}
			ref := strings.Trim(strings.TrimSpace(segs[0]), "<>")
			u, err := url.Parse(ref)
			if err != nil {
				return "", false
			}
			next := *k.base
			next.Path, next.RawPath, next.RawQuery = u.Path, u.RawPath, u.RawQuery
			return next.String(), true
		}
	}
	return "", false
}
