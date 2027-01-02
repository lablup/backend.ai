//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// TestScenario_LineAndSecrets runs against a fake server: a failing REST and GraphQL response that
// echoes the token and a password, as sent, as is and as a URL, keeps both out of the errors, and
// so does a value that another field of the response holds.
func TestScenario_LineAndSecrets(t *testing.T) {
	const token, password, issued = "fake-token-value", `p"a\s&s<w>o r/d%`, "issued-secret-value"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ := io.ReadAll(r.Body)
		parts := []string{r.Header.Get("Authorization"), string(sent), password, url.QueryEscape(password), url.PathEscape(password)}
		echo, _ := json.Marshal(strings.Join(parts, " "))
		if r.URL.Path == graphQLPath {
			_, _ = io.WriteString(w, `{"data":{"token":"`+issued+`"},"errors":[{"message":`+string(echo)+`,"extensions":{"code":"user_create_conflict"}}]}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error_code":"user_read_forbidden","msg":`+string(echo)+`,"token":"`+issued+`"}`)
	}))
	defer fake.Close()
	var out strings.Builder
	s := newScenario(ScenarioOptions{Name: "user.create", Protocol: ProtocolGraphQL, Test: t.Name(), Endpoint: fake.URL, Token: token, Output: &out})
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

	// The pieces of the password that each form keeps, and the other secrets.
	kept := []string{token, issued, `p"a`, `p\"a`, `p\\\"a`, "p%22a", "o+r", "o%20r", "o r"}
	for _, err := range []error{restErr, graphQLErr, repeatedErr} {
		if err == nil {
			t.Fatal("a failed call returned no error")
		}
		msg := err.Error()
		for _, secret := range kept {
			if strings.Contains(msg, secret) {
				t.Errorf("the error keeps %q: %s", secret, msg)
			}
		}
		if !strings.Contains(msg, "[redacted]") {
			t.Errorf("the error lost the message: %s", msg)
		}
	}
	refused, ok := errors.AsType[*CallError](restErr)
	if !ok || refused.Status != http.StatusForbidden || !slices.Equal(refused.Codes, []string{"user_read_forbidden"}) {
		t.Errorf("the REST error = %v", restErr)
	}
	const want = `BAI-SCENARIO {"scenario":"user.create","protocol":"graphql","test":"TestScenario_LineAndSecrets","result":"fail","calls":[` +
		`{"phase":"setup","api":"GET /v2/users/{user_id}","status":403,"errors":["user_read_forbidden"]},` +
		`{"phase":"scenario","api":"createUser","status":200,"errors":["user_create_conflict"]}]}` + "\n"
	if got := out.String(); got != want {
		t.Errorf("line = %s, want %s", got, want)
	}
}

// TestScenario_GraphQLProblem: a request refused before GraphQL keeps the code of its problem.
func TestScenario_GraphQLProblem(t *testing.T) {
	const code = "auth_authenticate_unauthorized"
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"error_code":"`+code+`","msg":"the token is not valid"}`)
	}))
	defer fake.Close()
	var out strings.Builder
	s := newScenario(ScenarioOptions{Name: "user.create", Protocol: ProtocolGraphQL, Endpoint: fake.URL, Token: "fake-token-value", Output: &out})

	err := s.Call(PhaseScenario).GraphQL(t.Context(), Operation{Field: "createUser", Query: "q"}, nil)

	refused, ok := errors.AsType[*CallError](err)
	if !ok || refused.Status != http.StatusUnauthorized || !slices.Equal(refused.Codes, []string{code}) {
		t.Fatalf("error = %v", err)
	}
	if err := s.write("fail"); err != nil {
		t.Fatal(err)
	}
	if want := `"status":401,"errors":["` + code + `"]`; !strings.Contains(out.String(), want) {
		t.Errorf("line = %s, want %s", out.String(), want)
	}
}

// TestScenario_Result runs each way a scenario ends in a process of its own, since a panic ends the
// process, and reads the line it wrote.
func TestScenario_Result(t *testing.T) {
	const envEnding = "BAI_SCENARIO_ENDING"
	if ending := os.Getenv(envEnding); ending != "" {
		RunScenario(t, "scenario.end", ProtocolREST, func(t *testing.T, _ *Scenario) {
			switch ending {
			case "fatal":
				t.Fatal("fatal")
			case "failnow":
				t.FailNow()
			case "skip":
				t.Skip("skip")
			case "panic":
				panic("body panic")
			case "cleanup-panic":
				Cleanup(t, func(context.Context) error { panic("cleanup panic") })
			}
		})
		return
	}
	results := map[string]string{"return": "pass", "fatal": "fail", "failnow": "fail", "skip": "skip", "panic": "fail", "cleanup-panic": "fail"}
	for ending, result := range results {
		t.Run(ending, func(t *testing.T) {
			child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScenario_Result$", "-test.v")
			child.Env = append(os.Environ(), envEnding+"="+ending, envEndpoint+"=http://127.0.0.1:1", envToken+"=fake-token-value")
			out, err := child.CombinedOutput()

			want := `BAI-SCENARIO {"scenario":"scenario.end","protocol":"rest","test":"TestScenario_Result","result":"` + result + `","calls":[]}`
			if !strings.Contains(string(out), want+"\n") {
				t.Errorf("output = %s, want the line %s", out, want)
			}
			if failed := result == "fail"; failed != (err != nil) {
				t.Errorf("exit error = %v, want an error: %t", err, failed)
			}
			if strings.HasSuffix(ending, "panic") && !strings.Contains(string(out), "panic: ") {
				t.Errorf("the panic was recovered: %s", out)
			}
		})
	}
}

// TestScenario_CallAsUser runs against a fake server that refuses and echoes the token it got: the
// calls of the user carry the token of the user and stay out of the errors and the line.
func TestScenario_CallAsUser(t *testing.T) {
	const token, userToken, code = "fake-token-value", "fake-user-token-value", "user_read_forbidden"
	var sent []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, r.Header.Get("Authorization"))
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"error_code":"`+code+`","msg":"refused `+r.Header.Get("Authorization")+`"}`)
	}))
	defer fake.Close()
	t.Setenv(envUserToken, userToken)
	var out strings.Builder
	s := newScenario(ScenarioOptions{Name: "user.read", Protocol: ProtocolREST, Endpoint: fake.URL, Token: token, Output: &out})
	route := Route{Method: http.MethodGet, Path: "/v2/users"}

	userErr := s.CallAsUser(t, PhaseScenario).REST(t.Context(), route, nil, nil)
	adminErr := s.Call(PhaseCleanup).REST(t.Context(), route, nil, nil)

	refused, ok := errors.AsType[*CallError](userErr)
	if !ok || refused.Status != http.StatusForbidden || !slices.Equal(refused.Codes, []string{code}) {
		t.Fatalf("error = %v", userErr)
	}
	if want := []string{"Bearer " + userToken, "Bearer " + token}; !slices.Equal(sent, want) {
		t.Errorf("authorization = %q, want %q", sent, want)
	}
	if err := s.write("pass"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{userErr.Error(), adminErr.Error(), out.String()} {
		if strings.Contains(text, userToken) {
			t.Errorf("the token of the user is kept: %s", text)
		}
	}
}
