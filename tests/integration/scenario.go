//go:build integration

// The API scenarios run against a live server (INTEGRATION_ENDPOINT, INTEGRATION_TOKEN) and write
// one line each with the APIs they called. The /test-guide skill defines the line, which readers
// outside this repository parse: do not change its format.

package integration

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	envToken       = "INTEGRATION_TOKEN"
	envUserToken   = "INTEGRATION_USER_TOKEN"
	scenarioMarker = "BAI-SCENARIO "
	requestTimeout = 30 * time.Second
)

// Protocol is how a scenario calls the server.
type Protocol string

const (
	ProtocolGraphQL Protocol = "graphql"
	ProtocolREST    Protocol = "rest"
)

// Phase tells the calls of a scenario from those that prepare and remove its resources.
type Phase string

const (
	PhaseSetup    Phase = "setup"
	PhaseScenario Phase = "scenario"
	PhaseCleanup  Phase = "cleanup"
)

type apiCall struct {
	Phase  Phase    `json:"phase"`
	API    string   `json:"api"`
	Status int      `json:"status"`
	Errors []string `json:"errors,omitempty"`
}

func (c apiCall) equal(o apiCall) bool {
	return c.Phase == o.Phase && c.API == o.API && c.Status == o.Status && slices.Equal(c.Errors, o.Errors)
}

type scenarioLine struct {
	Scenario string    `json:"scenario"`
	Protocol Protocol  `json:"protocol"`
	Test     string    `json:"test"`
	Result   string    `json:"result"`
	Calls    []apiCall `json:"calls"`
}

// ScenarioOptions is what a scenario is made of.
type ScenarioOptions struct {
	Name     string
	Protocol Protocol
	// Test is the name of the test that runs the scenario.
	Test     string
	Endpoint string
	Token    string
	// Output receives the line of the scenario.
	Output io.Writer
}

// Scenario calls the server and records the calls.
type Scenario struct {
	opts   ScenarioOptions
	client *http.Client

	mu      sync.Mutex
	calls   []apiCall
	secrets []string
}

func newScenario(opts ScenarioOptions) *Scenario {
	s := &Scenario{opts: opts, client: &http.Client{Timeout: requestTimeout}, calls: []apiCall{}}
	s.Secret(opts.Token)
	return s
}

// RunScenario runs body as the scenario of the name, which is that of the WebUI scenario. It skips
// the test without INTEGRATION_ENDPOINT and fails it without INTEGRATION_TOKEN. The line is written
// when the test ends, after the cleanups body registers. A panic is not recovered.
func RunScenario(t *testing.T, name string, protocol Protocol, body func(*testing.T, *Scenario)) {
	t.Helper()
	s := newScenario(ScenarioOptions{Name: name, Protocol: protocol, Test: t.Name(), Endpoint: Endpoint(t), Token: os.Getenv(envToken), Output: os.Stdout})
	// A panic does not mark the test as failed before the cleanups run, so the line tells by
	// finished.
	finished := false
	t.Cleanup(func() {
		result := "pass"
		switch {
		case t.Failed():
			result = "fail"
		case t.Skipped():
			result = "skip"
		case !finished:
			result = "fail"
		}
		if err := s.write(result); err != nil {
			t.Error(err)
		}
	})
	if s.opts.Token == "" {
		t.Fatalf("%s is set and %s is not", envEndpoint, envToken)
	}
	body(t, s)
	finished = true
}

// Name returns a resource name that no other run uses.
func (s *Scenario) Name(prefix string) string {
	const suffixLen = 8
	return prefix + "-" + strings.ToLower(rand.Text()[:suffixLen])
}

// Secret keeps the value, a password or a token, out of the errors of the calls.
func (s *Scenario) Secret(value string) {
	if value == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets = append(s.secrets, value)
}

func (s *Scenario) redact(text string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var forms []string
	for _, secret := range s.secrets {
		forms = append(forms, escapedForms(secret)...)
	}
	// The longest first, so that a form inside another does not leave a part of it.
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	for _, form := range forms {
		text = strings.ReplaceAll(text, form, "[redacted]")
	}
	return text
}

// escapedForms returns the value as it is and URL escaped, each also JSON escaped once or twice (a
// JSON request echoed in a JSON message).
func escapedForms(value string) []string {
	query := url.QueryEscape(value)
	var forms []string
	for _, plain := range []string{value, query, strings.ReplaceAll(query, "+", "%20"), url.PathEscape(value)} {
		forms = append(forms, plain)
		for _, once := range jsonEscaped(plain) {
			forms = append(forms, once)
			forms = append(forms, jsonEscaped(once)...)
		}
	}
	return forms
}

// jsonEscaped returns the content of the JSON string of the value as encoders write it: with and
// without the HTML characters escaped, and with the slash escaped.
func jsonEscaped(value string) []string {
	var forms []string
	for _, escapeHTML := range []bool{true, false} {
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(escapeHTML)
		if err := enc.Encode(value); err != nil {
			continue
		}
		quoted := strings.TrimSuffix(buf.String(), "\n")
		content := quoted[1 : len(quoted)-1]
		forms = append(forms, content, strings.ReplaceAll(content, "/", `\/`))
	}
	return forms
}

// record appends the call; a call equal to the one before it, as of a poll, is kept once.
func (s *Scenario) record(c apiCall) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := len(s.calls); n > 0 && s.calls[n-1].equal(c) {
		return
	}
	s.calls = append(s.calls, c)
}

// write writes the line in one Write, so that no other output splits it.
func (s *Scenario) write(result string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	body, err := json.Marshal(scenarioLine{Scenario: s.opts.Name, Protocol: s.opts.Protocol, Test: s.opts.Test, Result: result, Calls: s.calls})
	if err != nil {
		return fmt.Errorf("encode the scenario line: %w", err)
	}
	if _, err := io.WriteString(s.opts.Output, scenarioMarker+string(body)+"\n"); err != nil {
		return fmt.Errorf("write the scenario line: %w", err)
	}
	return nil
}
