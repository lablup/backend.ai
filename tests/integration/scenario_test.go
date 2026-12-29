//go:build integration

package integration

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestScenario_LineAndSecrets runs against a fake server: a failing REST and GraphQL response that
// echoes the token and a password keeps both out of the errors and the line.
func TestScenario_LineAndSecrets(t *testing.T) {
	const token, password = "fake-token-value", "fake-password-value"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		echo := r.Header.Get("Authorization") + " " + strings.ReplaceAll(string(sent), `"`, "'")
		if r.URL.Path == graphQLPath {
			_, _ = io.WriteString(w, `{"errors":[{"message":"`+echo+`","extensions":{"code":"user_create_conflict"}}]}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error_code":"user_read_forbidden","msg":"`+echo+`"}`)
	}))
	defer fake.Close()
	var out strings.Builder
	s := newScenario(ScenarioOptions{Name: "user.create", Protocol: ProtocolGraphQL, Endpoint: fake.URL, Token: token, Output: &out})
	s.Secret(password)

	route := Route{Method: http.MethodGet, Path: "/v2/users/{user_id}", Args: []string{"some-id"}}
	restErr := s.Call(PhaseSetup).REST(t.Context(), route, map[string]any{"password": password}, nil)
	op := Operation{Field: "createUser", Query: "q", Variables: map[string]any{"password": password}}
	graphQLErr := s.Call(PhaseScenario).GraphQL(t.Context(), op, nil)
	// Repeated as a poll does: kept once.
	repeatedErr := s.Call(PhaseScenario).GraphQL(t.Context(), op, nil)
	if err := s.write("fail"); err != nil {
		t.Fatal(err)
	}

	for _, err := range []error{restErr, graphQLErr, repeatedErr} {
		if err == nil {
			t.Fatal("a failed call returned no error")
		}
		if msg := err.Error(); strings.Contains(msg, token) || strings.Contains(msg, password) || !strings.Contains(msg, "[redacted]") {
			t.Errorf("the error keeps a secret or lost the body: %s", msg)
		}
	}
	const want = `BAI-SCENARIO {"scenario":"user.create","protocol":"graphql","result":"fail","calls":[` +
		`{"phase":"setup","api":"GET /v2/users/{user_id}","status":403,"errors":["user_read_forbidden"]},` +
		`{"phase":"scenario","api":"createUser","status":200,"errors":["user_create_conflict"]}]}` + "\n"
	if got := out.String(); got != want {
		t.Errorf("line = %s, want %s", got, want)
	}
}
