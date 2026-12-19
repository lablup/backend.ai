package webhook_test

import (
	"crypto/hmac"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/webhook"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

const signingSecret = "webhook-secret"

// server is a customer server with the users of tools/webhookstub.
type server struct {
	*httptest.Server
	calls       atomic.Int32
	badSig      atomic.Int32
	lastRequest atomic.Value
}

// tolerance is how far the time of a request may be from the time of the server.
const tolerance = 5 * time.Minute

// fresh reports whether the time stamp is a Unix time within the tolerance of the time of the
// test clock.
func (s *server) fresh(stamp string) bool {
	sec, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil {
		return false
	}
	d := authplugintest.NewEnv().Clock.Now().Sub(time.Unix(sec, 0))
	return d < tolerance && d > -tolerance
}

func newServer(t *testing.T, handler func(w http.ResponseWriter, req map[string]any)) *server {
	t.Helper()
	s := &server{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		stamp := r.Header.Get(webhook.TimestampHeader)
		if !hmac.Equal([]byte(r.Header.Get(webhook.SignatureHeader)), []byte(webhook.Sign([]byte(signingSecret), stamp, body))) || !s.fresh(stamp) {
			s.badSig.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var req map[string]any
		if err := json.Unmarshal(body, &req); err != nil {
			t.Error(err)
			return
		}
		s.lastRequest.Store(req)
		handler(w, req)
	}))
	t.Cleanup(s.Close)
	return s
}

func reply(w http.ResponseWriter, code int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, body)
}

func stub(w http.ResponseWriter, req map[string]any) {
	name, _ := req["username"].(string)
	pass, _ := req["password"].(string)
	input, _ := req["input"].(map[string]any)
	switch name {
	case "ok-user":
		if pass != "stub-pass" {
			reply(w, http.StatusUnauthorized, `{"status":"invalid_credentials"}`)
			return
		}
		reply(w, http.StatusOK, `{"status":"authenticated","subject":"webhook-ok-user-0001","profile":{"email":"ok-user@example.com","name":"ok-user"}}`)
	case "deny-user":
		reply(w, http.StatusForbidden, `{"status":"rejected","message":"denied"}`)
	case "down-user":
		reply(w, http.StatusServiceUnavailable, `{"status":"error","message":"down"}`)
	case "input-user":
		if input["otp"] == "123456" {
			reply(w, http.StatusOK, `{"status":"authenticated","subject":"webhook-input-user-0001"}`)
			return
		}
		reply(w, http.StatusOK, `{"status":"input_required","fields":[{"name":"otp"}],"message":"enter the code"}`)
	default:
		reply(w, http.StatusUnauthorized, `{"status":"invalid_credentials"}`)
	}
}

func settings(url string, extra string) json.RawMessage {
	return json.RawMessage(`{"url":"` + url + `"` + extra + `}`)
}

func secret() json.RawMessage { return json.RawMessage(`{"signing_secret":"` + signingSecret + `"}`) }

func newEnv(s *server) authplugintest.Env {
	env := authplugintest.NewEnv()
	env.HTTPClient = s.Client()
	return env
}

func TestContract(t *testing.T) {
	t.Parallel()
	s := newServer(t, stub)
	env := newEnv(s)
	reject := authplugin.Credential{Username: "deny-user", Password: "x"}
	down := authplugin.Credential{Username: "down-user", Password: "x"}
	authplugintest.RunCredential(t, authplugintest.CredentialCase{
		Instance:    authplugintest.Instance{Provider: webhook.Provider{}, Settings: settings(s.URL, ""), Secret: secret(), Env: &env},
		Valid:       authplugin.Credential{Username: "ok-user", Password: "stub-pass"},
		Invalid:     authplugin.Credential{Username: "ok-user", Password: "wrong"},
		Unknown:     authplugin.Credential{Username: "nobody", Password: "x"},
		Rejected:    &reject,
		Unavailable: &down,
		Input: &authplugintest.InputCase{
			Credential: authplugin.Credential{Username: "input-user", Password: "x"},
			Right:      map[string]string{"otp": "123456"},
			Wrong:      map[string]string{"otp": "000000"},
		},
	})
	if n := s.badSig.Load(); n != 0 {
		t.Errorf("%d requests carried a signature that does not verify", n)
	}
}

// closedServer is a server that was started and closed, so its address refuses connections.
func closedServer(t *testing.T) *server {
	t.Helper()
	s := newServer(t, stub)
	func() {
		defer s.Close()
	}()
	return s
}

func method(t *testing.T, s *server, settingsJSON, secretJSON json.RawMessage) authplugin.CredentialMethod {
	t.Helper()
	st, err := entityext.NewSettings(settingsJSON)
	if err != nil {
		t.Fatal(err)
	}
	m, err := webhook.Provider{}.Configure(newEnv(s).Env, authplugin.Config{Slug: "hook", Settings: st, Secret: secretJSON})
	if err != nil {
		t.Fatal(err)
	}
	return m.(authplugin.CredentialMethod)
}

func TestAssertion(t *testing.T) {
	t.Parallel()
	s := newServer(t, stub)
	got, err := method(t, s, settings(s.URL, ""), secret()).Authenticate(t.Context(), authplugin.Credential{Username: "ok-user", Password: "stub-pass"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Issuer != webhook.Issuer || got.Subject != "webhook-ok-user-0001" || got.Profile.Email != "ok-user@example.com" || got.Profile.FullName != "ok-user" {
		t.Errorf("assertion = %+v", got)
	}
}

func TestInputRequiredCarriesTheCredentialAndAsksTheFields(t *testing.T) {
	t.Parallel()
	s := newServer(t, stub)
	m := method(t, s, settings(s.URL, ""), secret())
	_, err := m.Authenticate(t.Context(), authplugin.Credential{Username: "input-user", Password: "pw"})
	need, ok := classify.AsInputRequired(err)
	if !ok || len(need.Fields) != 1 || need.Fields[0].Name != "otp" || need.Prompt != "enter the code" {
		t.Fatalf("err = %v, input = %+v", err, need)
	}
	got, err := m.Continue(t.Context(), authplugin.Continuation{Carry: need.Carry, Inputs: map[string]string{"otp": "123456"}})
	if err != nil || got.Subject != "webhook-input-user-0001" {
		t.Fatalf("Continue = %+v, %v", got, err)
	}
	req := s.lastRequest.Load().(map[string]any)
	if req["username"] != "input-user" || req["password"] != "pw" {
		t.Errorf("the second call carried %v, want the credential again", req)
	}
	if _, err := m.Continue(t.Context(), authplugin.Continuation{Carry: []byte("garbage"), Inputs: nil}); classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("Continue with a carry that does not decode = %v", err)
	}
}

func TestFailureDenies(t *testing.T) {
	t.Parallel()
	cred := authplugin.Credential{Username: "ok-user", Password: "stub-pass"}
	tests := map[string]func(w http.ResponseWriter, req map[string]any){
		"an answer that is not JSON": func(w http.ResponseWriter, _ map[string]any) { reply(w, 200, "<html>") },
		"an empty answer":            func(w http.ResponseWriter, _ map[string]any) { reply(w, 200, "") },
		"a 500":                      func(w http.ResponseWriter, _ map[string]any) { reply(w, 500, `{"status":"error"}`) },
		"authenticated with HTTP 500": func(w http.ResponseWriter, _ map[string]any) {
			reply(w, 500, `{"status":"authenticated","subject":"s"}`)
		},
		"authenticated with no subject": func(w http.ResponseWriter, _ map[string]any) { reply(w, 200, `{"status":"authenticated"}`) },
		"a status of no meaning":        func(w http.ResponseWriter, _ map[string]any) { reply(w, 200, `{"status":"allow"}`) },
		"input_required with no fields": func(w http.ResponseWriter, _ map[string]any) { reply(w, 200, `{"status":"input_required"}`) },
		"input_required with a nameless one": func(w http.ResponseWriter, _ map[string]any) {
			reply(w, 200, `{"status":"input_required","fields":[{"name":""}]}`)
		},
	}
	for name, h := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newServer(t, h)
			_, err := method(t, s, settings(s.URL, ""), secret()).Authenticate(t.Context(), cred)
			if got := classify.Classify(err); got != classify.ClassUnavailable {
				t.Errorf("class = %s (%v), want unavailable: the login must not pass", got, err)
			}
		})
	}
}

func TestUnreachableAndTimeout(t *testing.T) {
	t.Parallel()
	cred := authplugin.Credential{Username: "ok-user", Password: "stub-pass"}
	s := newServer(t, func(w http.ResponseWriter, _ map[string]any) {
		time.Sleep(300 * time.Millisecond)
		reply(w, 200, `{"status":"authenticated","subject":"late"}`)
	})
	_, err := method(t, s, settings(s.URL, `,"timeout":"50ms"`), secret()).Authenticate(t.Context(), cred)
	if got := classify.Classify(err); got != classify.ClassUnavailable {
		t.Errorf("a slow server is %s (%v), want unavailable", got, err)
	}

	gone := closedServer(t)
	m := method(t, gone, settings(gone.URL+"/?token=top-secret-token", ""), secret())
	_, err = m.Authenticate(t.Context(), cred)
	if got := classify.Classify(err); got != classify.ClassUnavailable {
		t.Errorf("a server that is down is %s (%v), want unavailable", got, err)
	}
	if strings.Contains(err.Error(), "top-secret-token") {
		t.Errorf("the error holds the address: %v", err)
	}
}

func TestWrongSigningSecretIsNotAuthenticated(t *testing.T) {
	t.Parallel()
	s := newServer(t, stub)
	m := method(t, s, settings(s.URL, ""), json.RawMessage(`{"signing_secret":"another"}`))
	_, err := m.Authenticate(t.Context(), authplugin.Credential{Username: "ok-user", Password: "stub-pass"})
	if err == nil {
		t.Fatal("a request the server refuses for its signature authenticated")
	}
	if err := m.Check(t.Context()); err == nil {
		t.Error("Check passed with a signature the server refuses")
	}
	if s.badSig.Load() == 0 {
		t.Error("the server saw no bad signature")
	}
}

func TestEmptyCredentialSendsNothing(t *testing.T) {
	t.Parallel()
	s := newServer(t, stub)
	m := method(t, s, settings(s.URL, ""), secret())
	for _, c := range []authplugin.Credential{{Username: "ok-user"}, {Password: "x"}} {
		if _, err := m.Authenticate(t.Context(), c); classify.Classify(err) != classify.ClassInvalidCredentials {
			t.Errorf("Authenticate(%v) = %v", c, err)
		}
	}
	if n := s.calls.Load(); n != 0 {
		t.Errorf("%d calls for credentials with an empty value", n)
	}
}

func TestSettingsAndSecretRules(t *testing.T) {
	t.Parallel()
	d := webhook.Provider{}.Descriptor()
	if err := d.Settings.Validate(json.RawMessage(`{"url":"https://hook.example/auth","timeout":"5s"}`)); err != nil {
		t.Errorf("a valid setting: %v", err)
	}
	for _, ok := range []string{`{"url":"http://127.0.0.1:8190/authenticate"}`, `{"url":"http://localhost/a"}`, `{"url":"http://[::1]:80/a"}`, `{"url":"https://x","email_verified":true}`} {
		if err := d.Settings.Validate(json.RawMessage(ok)); err != nil {
			t.Errorf("%s was refused: %v", ok, err)
		}
	}
	for name, raw := range map[string]string{
		"http to another host":  `{"url":"http://hook.example/auth"}`,
		"http to a private ip":  `{"url":"http://10.0.0.5/auth"}`,
		"a ldap url":            `{"url":"ldap://x"}`,
		"a long timeout":        `{"url":"https://x","timeout":"5m"}`,
		"over the client limit": `{"url":"https://x","timeout":"31s"}`,
		"a bad timeout":         `{"url":"https://x","timeout":"soon"}`,
		"a url with user":       `{"url":"https://u:p@x"}`,
		"failure_policy":        `{"url":"https://x","failure_policy":"allow"}`,
	} {
		if err := d.Settings.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := d.Secret.Validate(json.RawMessage(`{"signing_secret":""}`)); err == nil {
		t.Error("an empty signing secret was accepted")
	}
}

func TestTheSignatureCoversTheTimestamp(t *testing.T) {
	t.Parallel()
	var stamp, sig string
	var body []byte
	s := newServer(t, func(w http.ResponseWriter, _ map[string]any) { reply(w, 200, `{"status":"invalid_credentials"}`) })
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stamp, sig = r.Header.Get(webhook.TimestampHeader), r.Header.Get(webhook.SignatureHeader)
		body, _ = io.ReadAll(r.Body)
		reply(w, 200, `{"status":"invalid_credentials"}`)
	})
	_, _ = method(t, s, settings(s.URL, ""), secret()).Authenticate(t.Context(), authplugin.Credential{Username: "a", Password: "b"})
	if sig != webhook.Sign([]byte(signingSecret), stamp, body) {
		t.Errorf("the signature %q is not that of the timestamp %q and the body", sig, stamp)
	}
	if sig == webhook.Sign([]byte(signingSecret), "1", body) {
		t.Error("the signature does not depend on the timestamp")
	}
	if want := strconv.FormatInt(authplugintest.NewEnv().Clock.Now().Unix(), 10); stamp != want {
		t.Errorf("timestamp = %q, want the time of the clock %q", stamp, want)
	}
}

func TestARedirectIsNotFollowed(t *testing.T) {
	t.Parallel()
	var other atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		other.Add(1)
		reply(w, 200, `{"status":"authenticated","subject":"x"}`)
	}))
	t.Cleanup(target.Close)
	s := newServer(t, stub)
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	})
	_, err := method(t, s, settings(s.URL, ""), secret()).Authenticate(t.Context(), authplugin.Credential{Username: "ok-user", Password: "stub-pass"})
	if got := classify.Classify(err); got != classify.ClassUnavailable {
		t.Errorf("a redirect is %s (%v), want unavailable", got, err)
	}
	if other.Load() != 0 {
		t.Error("the redirect was followed")
	}
}

func TestTheEmailIsVerifiedOnlyWhenTheInstanceSaysSo(t *testing.T) {
	t.Parallel()
	s := newServer(t, stub)
	cred := authplugin.Credential{Username: "ok-user", Password: "stub-pass"}
	for extra, want := range map[string]bool{"": false, `,"email_verified":false`: false, `,"email_verified":true`: true} {
		got, err := method(t, s, settings(s.URL, extra), secret()).Authenticate(t.Context(), cred)
		if err != nil || got.Profile.Email == "" || got.Profile.EmailVerified != want {
			t.Errorf("settings %q: assertion = %+v, %v; want EmailVerified %v", extra, got.Profile, err, want)
		}
	}
}
