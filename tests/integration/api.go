//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

const (
	apiPath     = "/api"
	graphQLPath = apiPath + "/admin/gql"
)

// Caller makes the calls of one phase of a scenario.
type Caller struct {
	s     *Scenario
	phase Phase
}

// Call returns the caller of the phase.
func (s *Scenario) Call(phase Phase) Caller {
	return Caller{s: s, phase: phase}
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

// REST calls the route with in as the JSON body (nil sends none) and decodes a 2xx response into
// out (nil discards it). Another status is an error.
func (c Caller) REST(ctx context.Context, route Route, in, out any) error {
	res, err := c.send(ctx, route.Method, route.url(c.s.opts.Endpoint), in)
	record := apiCall{Phase: c.phase, API: route.name(), Status: res.status}
	defer func() { c.s.record(record) }()
	if err != nil {
		return c.fail(route.name(), err.Error())
	}
	if res.status < http.StatusOK || res.status >= http.StatusMultipleChoices {
		var problem struct {
			ErrorCode string `json:"error_code"`
		}
		if json.Unmarshal(res.body, &problem) == nil && problem.ErrorCode != "" {
			record.Errors = []string{problem.ErrorCode}
		}
		return c.fail(route.name(), fmt.Sprintf("status %d: %s", res.status, res.body))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(res.body, out); err != nil {
		return c.fail(route.name(), "decode the response: "+err.Error())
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
	Errors []struct {
		Extensions struct {
			Code string `json:"code"`
		} `json:"extensions"`
	} `json:"errors"`
}

// GraphQL sends the operation and decodes data.<field> into out (nil discards it). An error of
// the response is an error, whatever the HTTP status.
func (c Caller) GraphQL(ctx context.Context, op Operation, out any) error {
	in := map[string]any{"query": op.Query, "variables": op.Variables}
	res, err := c.send(ctx, http.MethodPost, strings.TrimRight(c.s.opts.Endpoint, "/")+graphQLPath, in)
	record := apiCall{Phase: c.phase, API: op.Field, Status: res.status}
	defer func() { c.s.record(record) }()
	if err != nil {
		return c.fail(op.Field, err.Error())
	}
	var body graphQLResponse
	decodeErr := json.Unmarshal(res.body, &body)
	for _, e := range body.Errors {
		code := e.Extensions.Code
		if code == "" {
			code = "unknown"
		}
		record.Errors = append(record.Errors, code)
	}
	if res.status != http.StatusOK || decodeErr != nil || len(body.Errors) > 0 {
		return c.fail(op.Field, fmt.Sprintf("status %d: %s", res.status, res.body))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body.Data[op.Field], out); err != nil {
		return c.fail(op.Field, "decode the response: "+err.Error())
	}
	return nil
}

// fail returns the error of a call with no secret in it.
func (c Caller) fail(api, detail string) error {
	return fmt.Errorf("%s %s: %s", c.phase, api, c.s.redact(detail))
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
	req.Header.Set("Authorization", "Bearer "+c.s.opts.Token)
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
