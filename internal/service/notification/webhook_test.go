package notificationservice_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/notificationdispatch"
	notificationservice "github.com/lablup/backend.ai/internal/service/notification"
)

func webhookMessage(t *testing.T, settings, secret string) notificationdispatch.Message {
	t.Helper()
	s, err := entityext.NewSettings([]byte(settings))
	if err != nil {
		t.Fatal(err)
	}
	return notificationdispatch.Message{
		HistoryID: uuid.Must(uuid.NewV7()), Body: `{"text":"hi"}`,
		Channel: notificationdispatch.Channel{Type: "webhook", Settings: s, Secret: secret},
	}
}

// The request carries the body, the settings headers, the secret headers, the history id and
// the signature of the body.
func TestWebhookSend(t *testing.T) {
	var gotBody []byte
	var gotHeader http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		gotHeader = r.Header.Clone()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	m := webhookMessage(t, `{"url":"`+srv.URL+`","headers":{"X-Team":"infra"}}`, `{"signing_key":"k","headers":{"Authorization":"Bearer t"}}`)
	if err := notificationservice.NewWebhook(nil).Send(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if string(gotBody) != m.Body {
		t.Errorf("body = %q, want %q", gotBody, m.Body)
	}
	mac := hmac.New(sha256.New, []byte("k"))
	mac.Write([]byte(m.Body))
	for k, want := range map[string]string{
		"X-Team": "infra", "Authorization": "Bearer t", "Content-Type": "application/json",
		notificationservice.HistoryIDHeader: m.HistoryID.String(),
		notificationservice.SignatureHeader: "sha256=" + hex.EncodeToString(mac.Sum(nil)),
	} {
		if got := gotHeader.Get(k); got != want {
			t.Errorf("header %s = %q, want %q", k, got, want)
		}
	}
}

// A status outside the success codes is an error with the start of the body; a redirect is
// not followed.
func TestWebhookSendFailures(t *testing.T) {
	redirected := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/target", http.StatusFound)
		case "/target":
			redirected = true
		default:
			http.Error(w, "no", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	for _, tt := range []struct{ name, settings, want string }{
		{"server error", `{"url":"` + srv.URL + `/x"}`, "answered 500: no"},
		{"redirect", `{"url":"` + srv.URL + `/redirect"}`, "answered 302"},
		{"custom codes", `{"url":"` + srv.URL + `/x","success_status_codes":[200]}`, "answered 500"},
		{"bad scheme", `{"url":"ftp://example.com"}`, "not an http or https url"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := notificationservice.NewWebhook(nil).Send(t.Context(), webhookMessage(t, tt.settings, ""))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Send() error = %v, want it to contain %q", err, tt.want)
			}
		})
	}
	if redirected {
		t.Error("the redirect was followed")
	}
}

func TestWebhookTypes(t *testing.T) {
	if got := notificationservice.NewWebhook(nil).Types(); len(got) != 1 || got[0] != "webhook" {
		t.Errorf("Types() = %v, want [webhook]", got)
	}
}

// The body of a failed answer is kept as text a text column stores: no invalid UTF-8, no NUL.
func TestWebhookFailureBodyIsStorable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("bad\xff\x00gateway\xc3"))
	}))
	defer srv.Close()
	err := notificationservice.NewWebhook(nil).Send(t.Context(), webhookMessage(t, `{"url":"`+srv.URL+`"}`, ""))
	if err == nil {
		t.Fatal("Send() error = nil, want an error")
	}
	if msg := err.Error(); !utf8.ValidString(msg) || strings.ContainsRune(msg, 0) || !strings.Contains(msg, "badgateway") {
		t.Errorf("error = %q, want valid UTF-8 without NUL and with the readable part of the body", msg)
	}
}
