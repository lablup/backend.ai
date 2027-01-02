//go:build integration

package integration

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

const (
	apiPath     = "/api"
	graphQLPath = apiPath + "/admin/gql"
)

// Caller makes the calls of one phase of a scenario.
type Caller struct {
	s     *Scenario
	phase Phase
	token string
}

// Call returns the caller of the phase.
func (s *Scenario) Call(phase Phase) Caller {
	return Caller{s: s, phase: phase, token: s.opts.Token}
}

// CallAsUser returns the caller of the phase that calls with the token of a plain user. It skips
// the test without INTEGRATION_USER_TOKEN.
func (s *Scenario) CallAsUser(t *testing.T, phase Phase) Caller {
	t.Helper()
	token := os.Getenv(envUserToken)
	if token == "" {
		t.Skipf("%s is not set", envUserToken)
	}
	s.Secret(token)
	return Caller{s: s, phase: phase, token: token}
}

// Route is a REST operation. Path is the template of api/openapi, such as
// /v2/deployments/{deployment_id}; Args fill its parameters in order.
type Route struct {
	Method string
	Path   string
	Args   []string
}

func (r Route) name() string {
	return r.Method + " " + r.Path
}

func (r Route) url(endpoint string) string {
	path := r.Path
	for _, arg := range r.Args {
		start := strings.Index(path, "{")
		end := strings.Index(path, "}")
		if start < 0 || end < start {
			break
		}
		path = path[:start] + url.PathEscape(arg) + path[end+1:]
	}
	return strings.TrimRight(endpoint, "/") + apiPath + path
}

// CallError is the failure of a call. A scenario that expects a refusal, or a cleanup that accepts
// a missing resource, reads Status and Codes with errors.AsType. Its message holds no secret.
type CallError struct {
	Phase Phase
	API   string
	// Status is 0 when no response came.
	Status int
	// Codes are the error codes of the response.
	Codes  []string
	detail string
}

func (e *CallError) Error() string {
	return fmt.Sprintf("%s %s: %s", e.Phase, e.API, e.detail)
}

// problem is the body of a refused request (RFC 7807). Its other fields stay out of the errors, so
// that a value the response issues does not reach the output.
type problem struct {
	ErrorCode string          `json:"error_code"`
	Msg       string          `json:"msg"`
	Data      json.RawMessage `json:"data"`
}

// problemOf returns the problem of a body, the zero value for a body that is none.
func problemOf(body []byte) problem {
	var p problem
	if json.Unmarshal(body, &p) != nil {
		return problem{}
	}
	return p
}

func (p problem) codes() []string {
	if p.ErrorCode == "" {
		return nil
	}
	return []string{p.ErrorCode}
}

func (p problem) detail(status int) string {
	return fmt.Sprintf("status %d: %s %s %s", status, p.ErrorCode, p.Msg, p.Data)
}

// REST calls the route with in as the JSON body (nil sends none) and decodes a 2xx response into
// out (nil discards it). The error of a call is a *CallError, as of another status.
func (c Caller) REST(ctx context.Context, route Route, in, out any) error {
	res, err := c.send(ctx, route.Method, route.url(c.s.opts.Endpoint), in)
	record := apiCall{Phase: c.phase, API: route.name(), Status: res.status}
	defer func() { c.s.record(record) }()
	if err != nil {
		return c.fail(record, err.Error())
	}
	if res.status < http.StatusOK || res.status >= http.StatusMultipleChoices {
		p := problemOf(res.body)
		record.Errors = p.codes()
		return c.fail(record, p.detail(res.status))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(res.body, out); err != nil {
		return c.fail(record, "decode the response: "+err.Error())
	}
	return nil
}

// Operation is a GraphQL request of one root field. Field names the call, and Query selects it
// without an alias.
type Operation struct {
	Field     string
	Query     string
	Variables map[string]any
}

type graphQLResponse struct {
	Data   map[string]json.RawMessage `json:"data"`
	Errors json.RawMessage            `json:"errors"`
}

// codes returns the code of each error, `unknown` for one without.
func (r graphQLResponse) codes() ([]string, error) {
	if len(r.Errors) == 0 {
		return nil, nil
	}
	var errs []struct {
		Extensions struct {
			Code string `json:"code"`
		} `json:"extensions"`
	}
	if err := json.Unmarshal(r.Errors, &errs); err != nil {
		return nil, fmt.Errorf("decode the errors: %w", err)
	}
	var codes []string
	for _, e := range errs {
		codes = append(codes, cmp.Or(e.Extensions.Code, "unknown"))
	}
	return codes, nil
}

// GraphQL sends the operation and decodes data.<field> into out (nil discards it). An error of
// the response is a *CallError, whatever the HTTP status.
func (c Caller) GraphQL(ctx context.Context, op Operation, out any) error {
	in := map[string]any{"query": op.Query, "variables": op.Variables}
	res, err := c.send(ctx, http.MethodPost, strings.TrimRight(c.s.opts.Endpoint, "/")+graphQLPath, in)
	record := apiCall{Phase: c.phase, API: op.Field, Status: res.status}
	defer func() { c.s.record(record) }()
	if err != nil {
		return c.fail(record, err.Error())
	}
	var body graphQLResponse
	decodeErr := json.Unmarshal(res.body, &body)
	codes, codesErr := body.codes()
	record.Errors = codes
	if len(codes) > 0 {
		// The data of the response stays out: it can hold a value the server issued.
		return c.fail(record, fmt.Sprintf("status %d: %s", res.status, body.Errors))
	}
	if res.status != http.StatusOK {
		// A request refused before GraphQL, as of an invalid token, answers a problem.
		p := problemOf(res.body)
		record.Errors = p.codes()
		return c.fail(record, p.detail(res.status))
	}
	if err := errors.Join(decodeErr, codesErr); err != nil {
		return c.fail(record, "decode the response: "+err.Error())
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body.Data[op.Field], out); err != nil {
		return c.fail(record, "decode the response: "+err.Error())
	}
	return nil
}

// fail returns the error of a call with no secret in it.
func (c Caller) fail(failed apiCall, detail string) error {
	return &CallError{Phase: c.phase, API: failed.API, Status: failed.Status, Codes: failed.Errors, detail: c.s.redact(detail)}
}

type response struct {
	status int
	body   []byte
}

// send returns the response of the request; its status is 0 when none came.
func (c Caller) send(ctx context.Context, method, target string, in any) (response, error) {
	var payload io.Reader
	if in != nil {
		encoded, err := json.Marshal(in)
		if err != nil {
			return response{}, fmt.Errorf("encode the request: %w", err)
		}
		payload = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return response{}, fmt.Errorf("make the request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.s.client.Do(req)
	if err != nil {
		return response{}, fmt.Errorf("send the request: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return response{status: res.StatusCode}, fmt.Errorf("read the response: %w", err)
	}
	return response{status: res.StatusCode, body: body}, nil
}
