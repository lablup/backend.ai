package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/api/middleware"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/usertoken"
)

type fakeTokens struct {
	cred     usertoken.Credential
	found    bool
	err      error
	touched  int
	touchErr error
}

func (f *fakeTokens) Lookup(context.Context, entity.UserTokenID) (usertoken.Credential, bool, error) {
	return f.cred, f.found, f.err
}

func (f *fakeTokens) SystemRole(userRole string) (rbac.SystemRole, error) {
	if userRole != "user" {
		return rbac.RoleUnknown, errors.New("unknown role")
	}
	return rbac.User, nil
}

func (f *fakeTokens) Touch(context.Context, entity.UserTokenID, time.Duration) error {
	f.touched++
	return f.touchErr
}

// fixture is a valid token, the store that holds it and the time it is read at.
type fixture struct {
	text   string
	tokens *fakeTokens
	now    time.Time
}

func tokenFixture(t *testing.T) fixture {
	t.Helper()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	id := uuid.Must(uuid.NewV7())
	secret := make([]byte, 32)
	secret[0] = 9
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	tokens := &fakeTokens{found: true, cred: usertoken.Credential{
		ID: entity.NewFieldID[entity.UserTokenKind](id), UserID: user, Kind: usertoken.KindPersonal, Hash: usertoken.Hash(secret),
		ExpiresAt: now.Add(time.Hour), UserRole: "user", Active: true,
	}}
	return fixture{text: usertoken.Compose(usertoken.KindPersonal, id, secret), tokens: tokens, now: now}
}

func authenticate(t *testing.T, tokens *fakeTokens, now time.Time, header string) error {
	t.Helper()
	r := httptest.NewRequest(http.MethodGet, "/api/v2/x", nil)
	if header != "" {
		r.Header.Set("Authorization", header)
	}
	_, err := middleware.NewBearerAuthenticator(tokens, func() time.Time { return now }, time.Minute).Authenticate(r)
	return err
}

func TestBearerAuthenticatesTheUserOfTheToken(t *testing.T) {
	f := tokenFixture(t)
	text, tokens, now := f.text, f.tokens, f.now
	r := httptest.NewRequest(http.MethodGet, "/api/v2/x", nil)
	r.Header.Set("Authorization", "Bearer "+text)
	u, err := middleware.NewBearerAuthenticator(tokens, func() time.Time { return now }, time.Minute).Authenticate(r)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != tokens.cred.UserID || u.Role != rbac.User {
		t.Errorf("user = %+v, want the user of the token", u)
	}
	if tokens.touched != 1 {
		t.Errorf("Touch ran %d times, want 1 for a token never used", tokens.touched)
	}
}

func TestBearerDoesNotTouchATokenUsedInTheLastMinute(t *testing.T) {
	f := tokenFixture(t)
	text, tokens, now := f.text, f.tokens, f.now
	recent := now.Add(-10 * time.Second)
	tokens.cred.LastUsedAt = &recent
	if err := authenticate(t, tokens, now, "Bearer "+text); err != nil {
		t.Fatal(err)
	}
	if tokens.touched != 0 {
		t.Errorf("Touch ran %d times, want none", tokens.touched)
	}
}

func TestBearerKeepsAuthenticatingWhenTheTouchFails(t *testing.T) {
	f := tokenFixture(t)
	text, tokens, now := f.text, f.tokens, f.now
	tokens.touchErr = errors.New("write failed")
	if err := authenticate(t, tokens, now, "Bearer "+text); err != nil {
		t.Fatalf("Authenticate = %v, want success", err)
	}
}

func TestBearerRejectsWith401(t *testing.T) {
	revoked := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	cases := map[string]func(*fakeTokens, *time.Time) string{
		"no header":      func(*fakeTokens, *time.Time) string { return "" },
		"not bearer":     func(*fakeTokens, *time.Time) string { return "Basic abc" },
		"malformed":      func(*fakeTokens, *time.Time) string { return "Bearer bai_personal_x" },
		"jwt":            func(*fakeTokens, *time.Time) string { return "Bearer eyJhbGciOiJIUzI1NiJ9.e30.c2ln" },
		"unknown row":    func(f *fakeTokens, _ *time.Time) string { f.found = false; return "" },
		"expired":        func(_ *fakeTokens, now *time.Time) string { *now = now.Add(2 * time.Hour); return "" },
		"revoked":        func(f *fakeTokens, _ *time.Time) string { f.cred.RevokedAt = &revoked; return "" },
		"inactive user":  func(f *fakeTokens, _ *time.Time) string { f.cred.Active = false; return "" },
		"another secret": func(f *fakeTokens, _ *time.Time) string { f.cred.Hash = usertoken.Hash([]byte("other")); return "" },
	}
	for name, mutate := range cases {
		f := tokenFixture(t)
		tokens, now := f.tokens, f.now
		header := mutate(tokens, &now)
		if header == "" && name != "no header" {
			header = "Bearer " + textFor(tokens)
		}
		err := authenticate(t, tokens, now, header)
		if kind, ok := errcode.KindOf(err); !ok || kind != errcode.Unauthorized {
			t.Errorf("%s: err = %v, want 401", name, err)
		}
	}
}

func textFor(f *fakeTokens) string {
	secret := make([]byte, 32)
	secret[0] = 9
	return usertoken.Compose(usertoken.KindPersonal, f.cred.ID.UUID(), secret)
}

func TestBearerAnswersAServerErrorWhenTheLookupFails(t *testing.T) {
	f := tokenFixture(t)
	text, tokens, now := f.text, f.tokens, f.now
	tokens.err = errors.New("database down")
	err := authenticate(t, tokens, now, "Bearer "+text)
	if kind, ok := errcode.KindOf(err); !ok || kind != errcode.Internal {
		t.Fatalf("err = %v, want Internal", err)
	}
}

func TestBearerAnswersAnUnknownRoleOnlyAfterTheHashMatched(t *testing.T) {
	f := tokenFixture(t)
	f.tokens.cred.UserRole = "stranger"
	err := authenticate(t, f.tokens, f.now, "Bearer "+f.text)
	if !errors.Is(err, errcode.Internal) {
		t.Errorf("a valid token of a user with an unknown role: err = %v, want Internal", err)
	}
	f.tokens.cred.Hash = usertoken.Hash(make([]byte, 32))
	err = authenticate(t, f.tokens, f.now, "Bearer "+f.text)
	if !errors.Is(err, errcode.Unauthorized) {
		t.Errorf("a wrong secret of a user with an unknown role: err = %v, want Unauthorized", err)
	}
}
