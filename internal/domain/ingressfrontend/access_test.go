package ingressfrontend

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
)

func TestParseAppHost(t *testing.T) {
	for _, tc := range []struct {
		host string
		want AppAddress
		ok   bool
	}{
		{"a.apps.example.com", AppAddress{"a", "apps.example.com", 443}, true},
		{"A.Apps.Example.COM:8443", AppAddress{"a", "apps.example.com", 8443}, true},
		{"a.apps.example.com:0", AppAddress{}, false},
		{"a.apps.example.com:65536", AppAddress{}, false},
		{"a.apps.example.com:+1", AppAddress{}, false},
		{"a.apps.example.com:", AppAddress{}, false},
		{"localhost", AppAddress{}, false},
		{".example.com", AppAddress{}, false},
		{"\u212a.example.com", AppAddress{}, false},
		{"[::1]:443", AppAddress{}, false},
		{"", AppAddress{}, false},
	} {
		if got, ok := ParseAppHost(tc.host); got != tc.want || ok != tc.ok {
			t.Errorf("ParseAppHost(%q) = %+v, %v", tc.host, got, ok)
		}
	}
}

func TestParseAuthorization(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	const secret = "secret-that-must-not-show"
	for _, tc := range []struct {
		name   string
		values []string
		hashed string
		row    bool
		ok     bool
	}{
		{"row id and secret", []string{"Bearer " + id.String() + "." + secret}, secret, true, true},
		{"scheme in any case", []string{"bAcKeNdAi a.b.c"}, "a.b.c", false, true},
		{"not a canonical id", []string{"Bearer urn:uuid:" + id.String() + "." + secret}, "", false, false},
		{"the secret alone", []string{"Bearer " + secret}, "", false, false},
		{"a JWT after a row id", []string{"Bearer " + id.String() + ".a.b.c"}, "", false, false},
		{"no header", nil, "", false, false},
		{"two headers", []string{"Bearer a", "Bearer a"}, "", false, false},
		{"empty", []string{""}, "", false, false},
		{"no token", []string{"Bearer "}, "", false, false},
		{"two spaces", []string{"Bearer  a"}, "", false, false},
		{"joined", []string{"Bearer a,Bearer b"}, "", false, false},
		{"other scheme", []string{"Basic a"}, "", false, false},
	} {
		got, ok := ParseAuthorization(tc.values)
		if ok != tc.ok || (got.ID != nil) != tc.row {
			t.Errorf("%s: ok = %v, row = %v", tc.name, ok, got.ID != nil)
		}
		if want := sha256.Sum256([]byte(tc.hashed)); tc.ok && string(got.Hash) != string(want[:]) {
			t.Errorf("%s: the hash is not of the expected text", tc.name)
		}
		if out := fmt.Sprintf("%v %+v", got, got); strings.Contains(out, secret) {
			t.Errorf("%s: the token is printed", tc.name)
		}
	}
}

func TestAccessCredentialAllows(t *testing.T) {
	frontend := entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7()))
	other := entity.NewFieldID[ingressfrontend.Kind](uuid.Must(uuid.NewV7()))
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	hash := TokenHash("hash")
	after, at := now.Add(time.Microsecond), now
	for _, tc := range []struct {
		name string
		c    AccessCredential
		want bool
	}{
		{"no expiry", AccessCredential{FrontendID: frontend, Hash: hash}, true},
		{"just before the expiry", AccessCredential{FrontendID: frontend, Hash: hash, ExpiresAt: &after}, true},
		{"at the expiry", AccessCredential{FrontendID: frontend, Hash: hash, ExpiresAt: &at}, false},
		{"other frontend", AccessCredential{FrontendID: other, Hash: hash}, false},
		{"other hash", AccessCredential{FrontendID: frontend, Hash: TokenHash("hasi")}, false},
		{"active user", AccessCredential{FrontendID: frontend, Hash: hash, User: &TokenUser{Active: true}}, true},
		{"inactive user", AccessCredential{FrontendID: frontend, Hash: hash, User: &TokenUser{}}, false},
	} {
		if got := tc.c.Allows(frontend, PresentedToken{Hash: hash}, now); got != tc.want {
			t.Errorf("%s = %v", tc.name, got)
		}
	}
}
