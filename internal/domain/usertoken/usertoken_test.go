package usertoken_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/usertoken"
)

func secret(b byte) []byte { return bytes.Repeat([]byte{b}, 32) }

func TestComposeAndParseRoundTrip(t *testing.T) {
	id := uuid.MustParse("01990000-0000-7000-8000-000000000001")
	text := usertoken.Compose(usertoken.KindPersonal, id, secret(7))
	if !strings.HasPrefix(text, "bai_personal_01990000000070008000000000000001_") {
		t.Fatalf("token = %q", text)
	}
	p, err := usertoken.Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != usertoken.KindPersonal || p.ID != id || !bytes.Equal(p.Secret, secret(7)) {
		t.Errorf("parsed = %+v", p)
	}
}

func TestParseRejectsMalformedText(t *testing.T) {
	id := uuid.MustParse("01990000-0000-7000-8000-000000000001")
	good := usertoken.Compose(usertoken.KindCLI, id, secret(1))
	flipped := good[:len(good)-1] + "0"
	if good[len(good)-1] == '0' {
		flipped = good[:len(good)-1] + "1"
	}
	cases := map[string]string{
		"empty":           "",
		"no prefix":       strings.TrimPrefix(good, "bai_"),
		"other prefix":    "xyz" + strings.TrimPrefix(good, "bai"),
		"unknown kind":    strings.Replace(good, "_cli_", "_jwt_", 1),
		"short":           good[:len(good)-2],
		"long":            good + "0",
		"checksum":        flipped,
		"changed secret":  good[:60] + "ff" + good[62:],
		"extra part":      good + "_x",
		"not hex":         strings.Replace(good, good[len(good)-20:len(good)-18], "zz", 1),
		"jwt":             "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2ln",
		"separator moved": strings.Replace(good, "_cli_", "cli__", 1),
	}
	for name, text := range cases {
		if _, err := usertoken.Parse(text); !errors.Is(err, usertoken.ErrMalformed) {
			t.Errorf("%s: err = %v, want ErrMalformed", name, err)
		}
	}
}

func TestBearerToken(t *testing.T) {
	for header, want := range map[string]string{"Bearer abc": "abc", "bearer abc": "abc", "BEARER abc": "abc"} {
		if got, ok := usertoken.BearerToken(header); !ok || got != want {
			t.Errorf("%q = %q, %v", header, got, ok)
		}
	}
	for _, header := range []string{"", "Bearer", "Bearer ", "Basic abc", "Bearer a b", "abc"} {
		if _, ok := usertoken.BearerToken(header); ok {
			t.Errorf("%q accepted", header)
		}
	}
}

func TestCredentialCheck(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	revoked := now.Add(-time.Hour)
	base := usertoken.Credential{Kind: usertoken.KindPersonal, Hash: usertoken.Hash(secret(3)), ExpiresAt: now.Add(time.Hour), Active: true}
	parsed := usertoken.Parsed{Kind: usertoken.KindPersonal, Secret: secret(3)}
	tests := []struct {
		name   string
		mutate func(*usertoken.Credential, *usertoken.Parsed)
		ok     bool
	}{
		{"valid", func(*usertoken.Credential, *usertoken.Parsed) {}, true},
		{"wrong secret", func(_ *usertoken.Credential, p *usertoken.Parsed) { p.Secret = secret(4) }, false},
		{"other kind", func(_ *usertoken.Credential, p *usertoken.Parsed) { p.Kind = usertoken.KindCLI }, false},
		{"expired", func(c *usertoken.Credential, _ *usertoken.Parsed) { c.ExpiresAt = now }, false},
		{"revoked", func(c *usertoken.Credential, _ *usertoken.Parsed) { c.RevokedAt = &revoked }, false},
		{"inactive user", func(c *usertoken.Credential, _ *usertoken.Parsed) { c.Active = false }, false},
	}
	for _, tt := range tests {
		c, p := base, parsed
		tt.mutate(&c, &p)
		err := c.Check(p, now)
		if (err == nil) != tt.ok || (err != nil && !errors.Is(err, usertoken.ErrRejected)) {
			t.Errorf("%s: err = %v", tt.name, err)
		}
	}
}

func TestNeedsTouchWaitsAMinute(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	recent, old := now.Add(-30*time.Second), now.Add(-time.Minute)
	minute := time.Minute
	if !(usertoken.Credential{}).NeedsTouch(now, minute) {
		t.Error("a token never used is touched")
	}
	if (usertoken.Credential{LastUsedAt: &recent}).NeedsTouch(now, minute) {
		t.Error("a token used 30s ago is not touched")
	}
	if !(usertoken.Credential{LastUsedAt: &old}).NeedsTouch(now, minute) {
		t.Error("a token used a minute ago is touched")
	}
}

func TestIssueInputValidate(t *testing.T) {
	ok := usertoken.IssueInput{Email: "a@example.com", Name: "ci", Kind: usertoken.KindPersonal, Lifetime: 90 * 24 * time.Hour}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*usertoken.IssueInput){
		"no email":      func(in *usertoken.IssueInput) { in.Email = "" },
		"empty name":    func(in *usertoken.IssueInput) { in.Name = "" },
		"long name":     func(in *usertoken.IssueInput) { in.Name = strings.Repeat("x", 65) },
		"cli kind":      func(in *usertoken.IssueInput) { in.Kind = usertoken.KindCLI },
		"no expiry":     func(in *usertoken.IssueInput) { in.Lifetime = 0 },
		"over a year":   func(in *usertoken.IssueInput) { in.Lifetime = usertoken.MaxLifetime + time.Second },
		"negative time": func(in *usertoken.IssueInput) { in.Lifetime = -time.Hour },
	} {
		in := ok
		mutate(&in)
		if err := in.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	long := ok
	long.Lifetime = usertoken.MaxLifetime
	if err := long.Validate(); err != nil {
		t.Errorf("a year: %v", err)
	}
}
