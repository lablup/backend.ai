package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/frametest"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/manager/app"
)

// spyOps counts the calls that reach the operations.
type spyOps struct {
	frametest.Ops
	creates int
}

func (s *spyOps) Create(ctx context.Context, in frametest.CreateInput) (frametest.Frame, error) {
	s.creates++
	return s.Ops.Create(ctx, in)
}

func newSpyAPI() (http.Handler, *spyOps) {
	spy := &spyOps{Ops: frametest.NewMemory()}
	return frameAPIWith(spy), spy
}

func fe(field, rule, param string) validate.FieldError {
	return validate.FieldError{Field: field, Rule: rule, Param: param}
}

func repeat(s string, n int) string { return strings.Repeat(s, n) }

func quote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// restCreate posts the body to the createFrame operation.
func restCreate(h http.Handler, body string) *httptest.ResponseRecorder {
	return serve(h, http.MethodPost, app.APIPrefix+"/v2/frames", body)
}

// gqlCreate runs the createFrame mutation with the body as the variable `input`.
func gqlCreate(t *testing.T, h http.Handler, body string) map[string]any {
	t.Helper()
	req, err := json.Marshal(map[string]any{
		"query":     `mutation($input: CreateFrameInput!) { createFrame(input: $input) { id name } }`,
		"variables": map[string]any{"input": json.RawMessage(body)},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(h, http.MethodPost, app.APIPrefix+"/admin/gql", string(req))
	if rec.Code != http.StatusOK && rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	return decode(t, rec)
}

func asFields(t *testing.T, v any) []validate.FieldError {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out []validate.FieldError
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("%s is not a field list: %v", b, err)
	}
	return out
}

// invalidInputs are inputs that break a tag, in a form both APIs accept.
func invalidInputs() []struct {
	name string
	body string
	want []validate.FieldError
} {
	return []struct {
		name string
		body string
		want []validate.FieldError
	}{
		{"name length 0", `{"name":""}`, []validate.FieldError{fe("name", "min", "1")}},
		{"name length max+1", `{"name":` + quote(repeat("a", 65)) + `}`, []validate.FieldError{fe("name", "max", "64")}},
		{"name hangul max+1", `{"name":` + quote(repeat("가", 65)) + `}`, []validate.FieldError{fe("name", "max", "64")}},
		{"optional over the limit", `{"name":"a","note":` + quote(repeat("n", 201)) + `}`, []validate.FieldError{fe("note", "max", "200")}},
		{"range below", `{"name":"a","size":0}`, []validate.FieldError{fe("size", "min", "1")}},
		{"range above", `{"name":"a","size":101}`, []validate.FieldError{fe("size", "max", "100")}},
		{"format in an object", `{"name":"a","owner":{"email":"x"}}`, []validate.FieldError{fe("owner.email", "email", "")}},
		{"list over the limit", `{"name":"a","parts":[{"label":"a"},{"label":"b"},{"label":"c"},{"label":"d"}]}`, []validate.FieldError{fe("parts", "max", "3")}},
		{"elements of a list", `{"name":"a","parts":[{"label":""},{"label":"ok"},{"label":` + quote(repeat("x", 17)) + `}]}`, []validate.FieldError{fe("parts[0].label", "min", "1"), fe("parts[2].label", "max", "16")}},
		{"several fields", `{"name":"","size":0,"owner":{"email":"x"},"parts":[{"label":""}]}`, []validate.FieldError{
			fe("name", "min", "1"), fe("owner.email", "email", ""), fe("parts[0].label", "min", "1"), fe("size", "min", "1"),
		}},
		{"NUL in a field", `{"name":"a\u0000b"}`, []validate.FieldError{fe("name", validate.RuleNUL, "")}},
		{"NUL in an optional field and a list element", `{"name":"a","note":"\u0000","parts":[{"label":"x"},{"label":"\u0000"}]}`, []validate.FieldError{
			fe("note", validate.RuleNUL, ""), fe("parts[1].label", validate.RuleNUL, ""),
		}},
		{"NUL and a length rule on one field", `{"name":` + quote(repeat("a", 64)+"\x00") + `}`, []validate.FieldError{fe("name", "max", "64"), fe("name", validate.RuleNUL, "")}},
	}
}

func TestInvalidInputIsRejectedBeforeTheOperation(t *testing.T) {
	for _, tt := range invalidInputs() {
		t.Run(tt.name, func(t *testing.T) {
			h, spy := newSpyAPI()

			rec := restCreate(h, tt.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("REST status = %d, want 400, body %s", rec.Code, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
				t.Fatalf("REST content type = %q", ct)
			}
			problem := decode(t, rec)
			if problem["error_code"] != "request_validate_bad-request" {
				t.Fatalf("REST error_code = %v", problem["error_code"])
			}
			restFields := asFields(t, problem["data"].(map[string]any)["errors"])

			got := gqlCreate(t, h, tt.body)
			errs, _ := got["errors"].([]any)
			if len(errs) != 1 {
				t.Fatalf("GraphQL errors = %v", got["errors"])
			}
			ext := errs[0].(map[string]any)["extensions"].(map[string]any)
			if ext["code"] != "request_validate_bad-request" {
				t.Fatalf("GraphQL code = %v", ext["code"])
			}
			gqlFields := asFields(t, ext["errors"])

			if !slices.Equal(restFields, tt.want) {
				t.Fatalf("REST fields = %v, want %v", restFields, tt.want)
			}
			if !slices.Equal(gqlFields, tt.want) {
				t.Fatalf("GraphQL fields = %v, want %v", gqlFields, tt.want)
			}
			if spy.creates != 0 {
				t.Fatalf("the operation ran %d times, want 0", spy.creates)
			}
		})
	}
}

func TestValidInputReachesTheOperation(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"name length 1", `{"name":"a"}`},
		{"name length max", `{"name":` + quote(repeat("a", 64)) + `}`},
		{"name hangul max", `{"name":` + quote(repeat("가", 64)) + `}`},
		{"range ends", `{"name":"a","size":1}`},
		{"range top", `{"name":"a","size":100}`},
		{"optional null", `{"name":"a","note":null,"size":null,"owner":null,"parts":null}`},
		{"empty list", `{"name":"a","parts":[]}`},
		{"list at the limit", `{"name":"a","parts":[{"label":"a"},{"label":"b"},{"label":"c"}]}`},
		{"object with a valid format", `{"name":"a","owner":{"email":"a@example.com"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, spy := newSpyAPI()
			if rec := restCreate(h, tt.body); rec.Code != http.StatusCreated {
				t.Fatalf("REST status = %d, body %s", rec.Code, rec.Body)
			}
			if got := gqlCreate(t, h, tt.body); got["errors"] != nil {
				t.Fatalf("GraphQL errors = %v", got["errors"])
			}
			if spy.creates != 2 {
				t.Fatalf("the operation ran %d times, want 2", spy.creates)
			}
		})
	}
}

func TestRequiredFieldMissingOrNull(t *testing.T) {
	for _, body := range []string{`{}`, `{"name":null}`} {
		t.Run("REST "+body, func(t *testing.T) {
			h, spy := newSpyAPI()
			rec := restCreate(h, body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
			}
			got := asFields(t, decode(t, rec)["data"].(map[string]any)["errors"])
			if !slices.Equal(got, []validate.FieldError{fe("name", "min", "1")}) {
				t.Fatalf("fields = %v", got)
			}
			if spy.creates != 0 {
				t.Fatalf("the operation ran")
			}
		})
		t.Run("GraphQL "+body, func(t *testing.T) {
			h, spy := newSpyAPI()
			got := gqlCreate(t, h, body)
			errs, _ := got["errors"].([]any)
			if len(errs) != 1 {
				t.Fatalf("errors = %v", got["errors"])
			}
			if code := errs[0].(map[string]any)["extensions"].(map[string]any)["code"]; code != "request_parse_bad-request" {
				t.Fatalf("code = %v, want request_parse_bad-request", code)
			}
			if spy.creates != 0 {
				t.Fatalf("the operation ran")
			}
		})
	}
}

func TestGraphQLOneOfInput(t *testing.T) {
	tests := []struct {
		name  string
		body  string
		want  []validate.FieldError
		reach int
	}{
		{"valid", `{"name":"a","target":{"byName":"x"}}`, nil, 1},
		{"rule of the chosen member", `{"name":"a","target":{"byName":""}}`, []validate.FieldError{fe("target.byName", "min", "1")}, 0},
		{"rule of the other member", `{"name":"a","target":{"byCode":` + quote(repeat("c", 17)) + `}}`, []validate.FieldError{fe("target.byCode", "max", "16")}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, spy := newSpyAPI()
			got := gqlCreate(t, h, tt.body)
			if tt.want == nil {
				if got["errors"] != nil {
					t.Fatalf("errors = %v", got["errors"])
				}
			} else {
				ext := got["errors"].([]any)[0].(map[string]any)["extensions"].(map[string]any)
				if fields := asFields(t, ext["errors"]); !slices.Equal(fields, tt.want) {
					t.Fatalf("fields = %v, want %v", fields, tt.want)
				}
			}
			if spy.creates != tt.reach {
				t.Fatalf("the operation ran %d times, want %d", spy.creates, tt.reach)
			}
		})
	}
}

func TestGraphQLArgumentWithoutInputObject(t *testing.T) {
	h, spy := newSpyAPI()
	got := gql(t, h, `{ frames(offset: -1) { totalCount } }`)
	ext := got["errors"].([]any)[0].(map[string]any)["extensions"].(map[string]any)
	if ext["code"] != "pagination_search_bad-request" || ext["errors"] != nil {
		t.Fatalf("extensions = %v", ext)
	}
	if spy.creates != 0 {
		t.Fatal("no create expected")
	}
}

func TestRejectionShowsNoInputValue(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.Level(-8)})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	const secret = "S3CR3T-pw"
	body := `{"name":` + quote(secret+repeat("x", 70)) + `,"note":"` + secret + `\u0000","owner":{"email":"` + secret + `"},"parts":[{"label":` + quote(secret+secret) + `}]}`
	h, _ := newSpyAPI()

	rec := restCreate(h, body)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("REST status = %d", rec.Code)
	}
	rest := rec.Body.String()
	gqlBody, err := json.Marshal(gqlCreate(t, h, body))
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"REST response": rest, "GraphQL response": string(gqlBody), "log": logs.String()} {
		if strings.Contains(text, secret) {
			t.Errorf("the %s shows the input value: %s", name, text)
		}
	}
	if !strings.Contains(logs.String(), "request_validate_bad-request") {
		t.Fatalf("the failure was not logged: %s", logs.String())
	}
}

// failingCreate returns an error without an errcode whose text must not reach the client.
type failingCreate struct{ frametest.Ops }

func (failingCreate) Create(context.Context, frametest.CreateInput) (frametest.Frame, error) {
	return frametest.Frame{}, errors.New("INTERNAL dsn=postgres://u:pw@db")
}

// A client names the first element of the error path with an alias. An internal error
// answers the same with or without an alias named `variable`.
func TestAliasDoesNotChangeAnInternalError(t *testing.T) {
	h := frameAPIWith(failingCreate{frametest.NewMemory()})
	for _, alias := range []string{"", "variable: ", "input: "} {
		got := gql(t, h, `mutation { `+alias+`createFrame(input: {name: "a"}) { id } }`)
		e := got["errors"].([]any)[0].(map[string]any)
		if code := e["extensions"].(map[string]any)["code"]; code != "server_handle_internal" {
			t.Fatalf("alias %q: code = %v", alias, code)
		}
		if e["message"] != "Internal Server Error" {
			t.Fatalf("alias %q: message = %v", alias, e["message"])
		}
	}
}

func TestVariableCoercionFailureIsARequestError(t *testing.T) {
	h, spy := newSpyAPI()
	for _, body := range []string{`{"name":"a","size":"x"}`, `{"name":{"k":"v"}}`, `{"name":"a","unknown":1}`} {
		got := gqlCreate(t, h, body)
		e := got["errors"].([]any)[0].(map[string]any)
		if code := e["extensions"].(map[string]any)["code"]; code != "request_parse_bad-request" {
			t.Fatalf("%s: code = %v", body, code)
		}
	}
	if spy.creates != 0 {
		t.Fatal("the operation ran")
	}
}
