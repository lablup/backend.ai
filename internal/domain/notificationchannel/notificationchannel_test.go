package notificationchannel_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationchannel"
)

func registry(t *testing.T) *notificationchannel.Registry {
	t.Helper()
	r, err := notificationchannel.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRegistryHasWebhookAndEmail(t *testing.T) {
	r := registry(t)
	names := r.Names()
	if !slices.Contains(names, notificationchannel.Webhook) || !slices.Contains(names, notificationchannel.Email) {
		t.Fatalf("names = %v", names)
	}
	if r.Kind() != "notification_channel" {
		t.Fatalf("kind = %q", r.Kind())
	}
}

func TestWebhookSettings(t *testing.T) {
	r := registry(t)
	cases := []struct {
		name     string
		settings string
		secret   string
		ok       bool
	}{
		{"url only", `{"url":"https://example.com/hook"}`, "", true},
		{"all fields", `{"url":"http://example.com","content_type":"application/json","headers":{"X-A":"b"},"timeout_seconds":5,"success_status_codes":[200,204]}`, `{"signing_key":"k","headers":{"Authorization":"t"}}`, true},
		{"no url", `{}`, "", false},
		{"ftp url", `{"url":"ftp://example.com"}`, "", false},
		{"status out of range", `{"url":"https://example.com","success_status_codes":[99]}`, "", false},
		{"bad header name", `{"url":"https://example.com","headers":{"bad name":"v"}}`, "", false},
		{"negative timeout", `{"url":"https://example.com","timeout_seconds":-1}`, "", false},
		{"unknown key", `{"url":"https://example.com","method":"PUT"}`, "", false},
		{"unknown secret key", `{"url":"https://example.com"}`, `{"password":"x"}`, false},
	}
	for _, c := range cases {
		var secret json.RawMessage
		if c.secret != "" {
			secret = json.RawMessage(c.secret)
		}
		_, err := r.Validate(errcode.Create, notificationchannel.Webhook, json.RawMessage(c.settings), secret)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
		if err != nil && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", c.name, err)
		}
	}
}

func TestEmailSettings(t *testing.T) {
	r := registry(t)
	const ok = `{"smtp_host":"smtp.example.com","smtp_port":587,"from_email":"a@example.com","to_emails":["b@example.com"]}`
	cases := []struct {
		name     string
		settings string
		ok       bool
	}{
		{"required only", ok, true},
		{"port zero", `{"smtp_host":"h","smtp_port":0,"from_email":"a@example.com","to_emails":["b@example.com"]}`, false},
		{"port too large", `{"smtp_host":"h","smtp_port":65536,"from_email":"a@example.com","to_emails":["b@example.com"]}`, false},
		{"no recipient", `{"smtp_host":"h","smtp_port":25,"from_email":"a@example.com","to_emails":[]}`, false},
		{"bad sender", `{"smtp_host":"h","smtp_port":25,"from_email":"nope","to_emails":["b@example.com"]}`, false},
		{"bad recipient", `{"smtp_host":"h","smtp_port":25,"from_email":"a@example.com","to_emails":["nope"]}`, false},
		{"empty host", `{"smtp_host":" ","smtp_port":25,"from_email":"a@example.com","to_emails":["b@example.com"]}`, false},
	}
	for _, c := range cases {
		_, err := r.Validate(errcode.Create, notificationchannel.Email, json.RawMessage(c.settings), nil)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
	}
}

func TestCheckPairNeedsPasswordWithUsername(t *testing.T) {
	r := registry(t)
	settings, err := r.Validate(errcode.Create, notificationchannel.Email, json.RawMessage(
		`{"smtp_host":"h","smtp_port":25,"from_email":"a@example.com","to_emails":["b@example.com"],"username":"u"}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := notificationchannel.CheckPair(errcode.Create, notificationchannel.Email, settings, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no password = %v, want InvalidInput", err)
	}
	if err := notificationchannel.CheckPair(errcode.Create, notificationchannel.Email, settings, json.RawMessage(`{"password":"p"}`)); err != nil {
		t.Fatalf("with password = %v", err)
	}
	var plain entityext.Settings
	if err := notificationchannel.CheckPair(errcode.Create, notificationchannel.Webhook, plain, nil); err != nil {
		t.Fatalf("webhook = %v", err)
	}
}

func TestMergeSecret(t *testing.T) {
	cur := json.RawMessage(`{"signing_key":"old","headers":{"A":"1"}}`)
	got, err := notificationchannel.MergeSecret(errcode.Update, cur, json.RawMessage(`{"signing_key":"new"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(got, &m); err != nil {
		t.Fatal(err)
	}
	if string(m["signing_key"]) != `"new"` || string(m["headers"]) != `{"A":"1"}` {
		t.Fatalf("replace one key = %s", got)
	}
	got, err = notificationchannel.MergeSecret(errcode.Update, cur, json.RawMessage(`{"signing_key":null,"headers":null}`))
	if err != nil || got != nil {
		t.Fatalf("remove every key = %s, %v, want nil", got, err)
	}
	got, err = notificationchannel.MergeSecret(errcode.Update, nil, json.RawMessage(`{"headers":{"B":"2"}}`))
	if err != nil || string(got) != `{"headers":{"B":"2"}}` {
		t.Fatalf("add to none = %s, %v", got, err)
	}
	if _, err := notificationchannel.MergeSecret(errcode.Update, cur, json.RawMessage(`[1]`)); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("not an object = %v, want InvalidInput", err)
	}
}

func TestSecretFields(t *testing.T) {
	got, err := notificationchannel.SecretFields(json.RawMessage(`{"signing_key":"k","headers":{"A":"b"}}`))
	if err != nil || !slices.Equal(got, []string{"headers", "signing_key"}) {
		t.Fatalf("fields = %v, %v", got, err)
	}
	got, err = notificationchannel.SecretFields(nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("no secret = %v, %v, want an empty list", got, err)
	}
}

func TestCreateInputValidate(t *testing.T) {
	in := notificationchannel.CreateInput{Name: "n", Type: "webhook", Settings: json.RawMessage(`{}`)}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	in.Name = ""
	if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("empty name = %v", err)
	}
	in.Name, in.Settings = "n", nil
	if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no settings = %v", err)
	}
}

func TestValidateBulkIDs(t *testing.T) {
	if err := notificationchannel.ValidateBulkIDs(errcode.Purge, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("no ids = %v", err)
	}
}
