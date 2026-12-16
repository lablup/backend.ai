package registrynamespace_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/registrynamespace"
)

func TestSupports(t *testing.T) {
	tests := []struct {
		typ                  string
		scan, webhook, quota bool
	}{
		{"harbor2", true, true, true},
		{"docker", true, false, false},
		{"local", false, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.typ, func(t *testing.T) {
			if got := registrynamespace.SupportsScan(tt.typ); got != tt.scan {
				t.Errorf("SupportsScan = %v", got)
			}
			if got := registrynamespace.SupportsWebhook(tt.typ); got != tt.webhook {
				t.Errorf("SupportsWebhook = %v", got)
			}
			if got := registrynamespace.SupportsQuota(tt.typ); got != tt.quota {
				t.Errorf("SupportsQuota = %v", got)
			}
		})
	}
}

func TestScanInputValidate(t *testing.T) {
	ref := func(s string) *string { return &s }
	tests := []struct {
		name string
		in   registrynamespace.ScanInput
		ok   bool
	}{
		{"whole namespace", registrynamespace.ScanInput{}, true},
		{"one reference", registrynamespace.ScanInput{Reference: ref("library/python:3.12")}, true},
		{"empty", registrynamespace.ScanInput{Reference: ref("")}, false},
		{"longest", registrynamespace.ScanInput{Reference: ref(strings.Repeat("a", registrynamespace.MaxReferenceLength))}, true},
		{"too long", registrynamespace.ScanInput{Reference: ref(strings.Repeat("a", registrynamespace.MaxReferenceLength+1))}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.in.Validate()
			if (err == nil) != tt.ok {
				t.Fatalf("Validate() = %v, want ok %v", err, tt.ok)
			}
			if err != nil {
				wantKind(t, err, errcode.InvalidInput)
			}
		})
	}
}

func TestWebhookSecret(t *testing.T) {
	r := bytes.NewReader(bytes.Repeat([]byte{0xab}, 64))
	a, err := registrynamespace.NewWebhookSecret(r)
	if err != nil {
		t.Fatal(err)
	}
	b, err := registrynamespace.NewWebhookSecret(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Value) != 64 || len(a.Hash) != 32 {
		t.Errorf("secret = %d hex digits, hash = %d bytes", len(a.Value), len(a.Hash))
	}
	if !registrynamespace.HashMatches(registrynamespace.HashSecret(a.Value), a.Hash) {
		t.Error("the secret does not match its hash")
	}
	if !registrynamespace.HashMatches(registrynamespace.HashSecret(b.Value), a.Hash) {
		t.Error("the same bytes make the same secret")
	}
	if _, err := registrynamespace.NewWebhookSecret(r); err == nil {
		t.Error("an exhausted source did not fail")
	}
}

func TestHashMatches(t *testing.T) {
	stored := registrynamespace.HashSecret("s3cret")
	tests := []struct {
		name   string
		header string
		stored []byte
		want   bool
	}{
		{"right", "s3cret", stored, true},
		{"wrong", "other", stored, false},
		{"missing header", "", stored, false},
		{"no stored hash", "s3cret", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := registrynamespace.HashMatches(registrynamespace.HashSecret(tt.header), tt.stored); got != tt.want {
				t.Errorf("HashMatches() = %v", got)
			}
		})
	}
}

func TestWebhookEvent(t *testing.T) {
	e := registrynamespace.WebhookEvent{Type: "PUSH_ARTIFACT", Repository: "python", Tags: []string{"3.12", "", "latest", "3.12"}}
	if !e.IsPush() {
		t.Error("PUSH_ARTIFACT is not a push")
	}
	if got, want := e.References(), []string{"python:3.12", "python:latest"}; !slices.Equal(got, want) {
		t.Errorf("References() = %v, want %v", got, want)
	}
	if (registrynamespace.WebhookEvent{Type: "DELETE_ARTIFACT"}).IsPush() {
		t.Error("DELETE_ARTIFACT is a push")
	}
}

func TestScanErrorKinds(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want errcode.Kind
	}{
		{"not ready", registrynamespace.ScanNotReady(errcode.Create), errcode.Conflict},
		{"scan off", registrynamespace.ScanOff(errcode.Create, "local"), errcode.Conflict},
		{"no webhook", registrynamespace.NoWebhook("docker"), errcode.InvalidInput},
		{"no quota", registrynamespace.NoQuota(errcode.Read, "docker"), errcode.Conflict},
		{"quota failed", registrynamespace.QuotaFailed(errcode.Update, "boom"), errcode.BadGateway},
		{"unauthorized", registrynamespace.WebhookUnauthorized(), errcode.Unauthorized},
		{"too many tags", registrynamespace.WebhookTooMany(), errcode.InvalidInput},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err == nil {
				t.Fatal("no error")
			}
			wantKind(t, tt.err, tt.want)
		})
	}
}
