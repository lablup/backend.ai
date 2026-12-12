package implementationapi_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/implementationapi"
	"github.com/lablup/backend.ai/internal/api/implshape"
	"github.com/lablup/backend.ai/internal/api/rest/problem"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/implementation"
)

type behavior struct{}

type webhookSettings struct {
	URL     string `json:"url"`
	Timeout int    `json:"timeout,omitempty"`
}

type webhookSecret struct {
	Token string `json:"token"`
}

func registry(t *testing.T, kind implementation.Kind) *implementation.Registry[behavior] {
	t.Helper()
	settings, err := implshape.NewStruct[webhookSettings](nil)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := implshape.NewStruct[webhookSecret](nil)
	if err != nil {
		t.Fatal(err)
	}
	plugin, err := implshape.NewSchema(json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"to":{"type":"string"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := implementation.NewRegistry[behavior](kind)
	for _, d := range []implementation.Definition[behavior]{
		{Name: "webhook", BuiltIn: true, Settings: settings, Secret: secret,
			QueryKeys: []implementation.QueryKey{{Name: "timeout", Type: implementation.KeyInteger}}},
		{Name: "email-plugin", Settings: plugin},
	} {
		if err := r.Register(d); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func TestListReturnsRegisteredImplementations(t *testing.T) {
	t.Parallel()
	svc, err := implementationapi.New(registry(t, "notification_channel"), registry(t, "idle_checker"))
	if err != nil {
		t.Fatal(err)
	}
	if got := svc.Kinds(); !slices.Equal(got, []implementation.Kind{"idle_checker", "notification_channel"}) {
		t.Fatalf("kinds %v", got)
	}
	list, err := svc.List("notification_channel")
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].Name != "email-plugin" || list[1].Name != "webhook" {
		t.Fatalf("list %+v", list)
	}
	email, webhook := list[0], list[1]
	if email.BuiltIn || !webhook.BuiltIn {
		t.Fatal("built-in flags")
	}
	if !slices.Equal(webhook.SecretFields, []string{"token"}) || webhook.SecretSchema == nil {
		t.Fatalf("webhook secret: %+v", webhook)
	}
	if len(email.SecretFields) != 0 || email.SecretSchema != nil {
		t.Fatalf("email takes no secret: %+v", email)
	}
	var schema struct {
		Type       string                     `json:"type"`
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(webhook.SettingsSchema, &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Type != "object" || !slices.Equal(schema.Required, []string{"url"}) || len(schema.Properties) != 2 {
		t.Fatalf("settings schema %s", webhook.SettingsSchema)
	}
	if len(webhook.QueryKeys) != 1 || webhook.QueryKeys[0].Name != "timeout" {
		t.Fatalf("query keys %+v", webhook.QueryKeys)
	}
	// The plugin schema is returned as it was given.
	if string(email.SettingsSchema) != `{"type":"object","additionalProperties":false,"properties":{"to":{"type":"string"}}}` {
		t.Fatalf("plugin schema %s", email.SettingsSchema)
	}
}

func TestListOfAnUnknownKind(t *testing.T) {
	t.Parallel()
	svc, err := implementationapi.New(registry(t, "notification_channel"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.List("deployment_strategy")
	if k, ok := errcode.KindOf(err); !ok || k != errcode.NotFound {
		t.Fatalf("err = %v", err)
	}
}

func TestNewRejectsTwoRegistriesOfAKind(t *testing.T) {
	t.Parallel()
	if _, err := implementationapi.New(registry(t, "idle_checker"), registry(t, "idle_checker")); err == nil {
		t.Fatal("expected an error")
	}
}

func TestFieldPathsReachTheProblemResponse(t *testing.T) {
	t.Parallel()
	r := registry(t, "notification_channel")
	const leak = "super-secret-token"
	_, err := r.Validate(errcode.Update, "webhook", json.RawMessage(`{"url":5,"bogus":"`+leak+`"}`), json.RawMessage(`{"token":7}`))
	if err == nil {
		t.Fatal("expected an error")
	}
	status, body := problem.Of(err)
	if status != http.StatusBadRequest || body.Data == nil {
		t.Fatalf("status %d body %+v", status, body)
	}
	got := map[string]string{}
	for _, f := range body.Data.Errors {
		got[f.Field] = f.Rule
	}
	if got["settings.url"] != "type" || got["settings.bogus"] != "unknown" {
		t.Fatalf("fields %v", got)
	}
	out, err := json.Marshal(body)
	if err != nil || strings.Contains(string(out), leak) {
		t.Fatalf("body %s, %v", out, err)
	}
	if body.ErrorCode != "implementation_update_bad-request" {
		t.Fatalf("code %s", body.ErrorCode)
	}
	_, err = r.Validate(errcode.Update, "webhook", json.RawMessage(`{"url":"u"}`), json.RawMessage(`{"token":7}`))
	_, body = problem.Of(err)
	if body.Data == nil || body.Data.Errors[0].Field != "secret.token" {
		t.Fatalf("secret path: %+v", body.Data)
	}
}
