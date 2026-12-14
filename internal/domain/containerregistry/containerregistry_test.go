package containerregistry_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
)

func TestWebhookSecretIsStoredAsHashAndVerified(t *testing.T) {
	s, err := containerregistry.NewWebhookSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Plain()) != 43 {
		t.Errorf("plain length = %d, want 43 (256 bits, base64url)", len(s.Plain()))
	}
	if len(s.Hash()) != 32 || bytes.Contains(s.Hash(), []byte(s.Plain())) {
		t.Errorf("hash = %x", s.Hash())
	}
	if !containerregistry.VerifyWebhook(s.Hash(), s.Plain()) {
		t.Error("the generated value does not verify")
	}
	if containerregistry.VerifyWebhook(s.Hash(), s.Plain()+"x") || containerregistry.VerifyWebhook(s.Hash(), "") {
		t.Error("a wrong or an empty value verifies")
	}
	other, err := containerregistry.NewWebhookSecret()
	if err != nil {
		t.Fatal(err)
	}
	if other.Plain() == s.Plain() || containerregistry.VerifyWebhook(s.Hash(), other.Plain()) {
		t.Error("two generated secrets are not independent")
	}
}

func TestWebhookHashIsSHA256OfTheValue(t *testing.T) {
	// The migration hashes the plaintext of main with sha256(convert_to(x, 'UTF8')).
	got := fmt.Sprintf("%x", containerregistry.WebhookHash("abc"))
	const want = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if got != want {
		t.Errorf("hash = %s, want %s", got, want)
	}
}

func TestVerifyWebhookRejectsWithoutAStoredHash(t *testing.T) {
	good := containerregistry.WebhookHash("v")
	for name, stored := range map[string][]byte{"nil": nil, "empty": {}, "short": good[:31], "long": append(slices.Clone(good), 0)} {
		if containerregistry.VerifyWebhook(stored, "v") {
			t.Errorf("%s hash verifies", name)
		}
	}
	if !containerregistry.VerifyWebhook(good, "v") {
		t.Error("the right hash does not verify")
	}
}

func TestHashIsACopy(t *testing.T) {
	s, err := containerregistry.NewWebhookSecret()
	if err != nil {
		t.Fatal(err)
	}
	h := s.Hash()
	h[0] ^= 0xff
	if !containerregistry.VerifyWebhook(s.Hash(), s.Plain()) {
		t.Error("changing the returned hash changed the secret")
	}
}

func TestWebhookSecretAndCredentialHideTheirValue(t *testing.T) {
	s, err := containerregistry.NewWebhookSecret()
	if err != nil {
		t.Fatal(err)
	}
	c := containerregistry.Credential{Type: containerregistry.CredentialBasic, Principal: "user", Secret: "hunter2-secret"}
	for _, v := range []any{s, &s, c, &c} {
		for _, text := range []string{fmt.Sprint(v), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v)} {
			if strings.Contains(text, s.Plain()) || strings.Contains(text, "hunter2-secret") {
				t.Errorf("a value shows its secret: %s", text)
			}
		}
	}
	for _, lv := range []slog.LogValuer{s, c} {
		if text := lv.LogValue().String(); strings.Contains(text, s.Plain()) || strings.Contains(text, "hunter2-secret") {
			t.Errorf("log value shows its secret: %s", text)
		}
	}
}

func TestCredentialCheck(t *testing.T) {
	long := strings.Repeat("x", 1025)
	cases := []struct {
		name string
		c    containerregistry.Credential
		want []string
	}{
		{"basic", containerregistry.Credential{Type: "basic", Principal: "u", Secret: "p"}, nil},
		{"token without a principal", containerregistry.Credential{Type: "token", Secret: "t"}, nil},
		{"token with a principal", containerregistry.Credential{Type: "token", Principal: "me", Secret: "t"}, nil},
		{"aws key", containerregistry.Credential{Type: "aws_key", Principal: "AKIA", Secret: "s"}, nil},
		{"basic without a principal", containerregistry.Credential{Type: "basic", Secret: "p"}, []string{"principal"}},
		{"aws key without a principal", containerregistry.Credential{Type: "aws_key", Secret: "s"}, []string{"principal"}},
		{"no secret", containerregistry.Credential{Type: "token"}, []string{"secret"}},
		{"secret of 1025 bytes", containerregistry.Credential{Type: "token", Secret: long}, []string{"secret"}},
		{"secret of 1024 bytes", containerregistry.Credential{Type: "token", Secret: long[:1024]}, nil},
		{"principal of 256 bytes", containerregistry.Credential{Type: "token", Principal: long[:256], Secret: "s"}, []string{"principal"}},
		{"unknown type", containerregistry.Credential{Type: "oauth", Principal: "u", Secret: "s"}, []string{"type"}},
		{"no type", containerregistry.Credential{Principal: "u", Secret: "s"}, []string{"type"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			for _, f := range c.c.Check() {
				got = append(got, f.Path)
				if strings.Contains(f.Msg, "xxxx") {
					t.Errorf("message holds the value: %s", f.Msg)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("paths = %v, want %v", got, c.want)
			}
		})
	}
}
