package app

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestTheAuthProviderKindOfTheDomainIsTheKindOfThePlugins(t *testing.T) {
	if authprovider.Kind != authplugin.Kind {
		t.Fatalf("authprovider.Kind = %q, authplugin.Kind = %q", authprovider.Kind, authplugin.Kind)
	}
}

func TestTheRegistriesHoldTheLoginMethodKinds(t *testing.T) {
	regs, err := newRegistries()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := authProviderRegistry(regs.switchables()); err != nil {
		t.Errorf("the login method registry is not in switchables: %v", err)
	}
	if _, err := authProviderRegistry(nil); err == nil {
		t.Error("a list with no login method registry is accepted")
	}
}

func TestAuthAddresses(t *testing.T) {
	env := authplugintest.NewEnv().Env
	reg := authplugintest.Register(t, authplugintest.FakeRedirect{}, authplugintest.FakeCredential{})
	redirect, err := entityext.NewSettings(authplugintest.FakeRedirectSettings("https://idp.example/authorize", false))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := entityext.NewSettings(authplugintest.FakeCredentialSettings(map[string]string{"a": "b"}))
	if err != nil {
		t.Fatal(err)
	}
	a := authAddresses{publicURL: "https://api.example", registry: reg, env: env}
	got := a.Addresses(string(authplugintest.FakeRedirectName), "corp", redirect, nil)
	want := authprovider.Addresses{
		Callback:          "https://api.example/api/v2/auth/redirect/corp/callback",
		BackchannelLogout: "https://api.example/api/v2/auth/redirect/corp/backchannel-logout",
	}
	if got != want {
		t.Errorf("a redirect method: %+v, want %+v", got, want)
	}
	if got := a.Addresses(string(authplugintest.FakeCredentialName), "corp", credential, nil); got != (authprovider.Addresses{}) {
		t.Errorf("a credential method has addresses: %+v", got)
	}
	if got := a.Addresses("password", "password", credential, nil); got != (authprovider.Addresses{}) {
		t.Errorf("a kind that is not registered has addresses: %+v", got)
	}
	if got := a.Addresses(string(authplugintest.FakeRedirectName), "corp", credential, nil); got != (authprovider.Addresses{}) {
		t.Errorf("settings the plugin refuses have addresses: %+v", got)
	}
	none := authAddresses{registry: reg, env: env}
	if got := none.Addresses(string(authplugintest.FakeRedirectName), "corp", redirect, nil); got != (authprovider.Addresses{}) {
		t.Errorf("a server with no public address has addresses: %+v", got)
	}
}

type fakeTargets struct {
	target authprovider.TestTarget
	err    error
}

func (f fakeTargets) TestTarget(context.Context, entity.AuthProviderID) (authprovider.TestTarget, error) {
	return f.target, f.err
}

func TestAuthProviderTester(t *testing.T) {
	env := authplugintest.NewEnv().Env
	reg := authplugintest.Register(t, authplugintest.FakeCredential{})
	id := entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7()))
	target := func(kind, settings string) fakeTargets {
		s, err := entityext.NewSettings([]byte(settings))
		if err != nil {
			t.Fatal(err)
		}
		return fakeTargets{target: authprovider.TestTarget{Kind: kind, Slug: "corp", Settings: s, Secret: json.RawMessage(`{}`)}}
	}
	run := func(f fakeTargets) error {
		return (&authProviderTester{targets: f, registry: reg, env: env, timeout: time.Second}).TestAuthProvider(t.Context(), id)
	}
	kind := string(authplugintest.FakeCredentialName)
	if err := run(target(kind, string(authplugintest.FakeCredentialSettings(map[string]string{"a": "b"})))); err != nil {
		t.Errorf("a working instance: %v", err)
	}
	if err := run(target(kind, `{"users":{}}`)); !errors.Is(err, errcode.BadGateway) {
		t.Errorf("a connection that fails = %v, want BadGateway", err)
	}
	if err := run(target("tape", `{}`)); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a kind that is not registered = %v, want InvalidInput", err)
	}
	if err := run(target(kind, `{"users":"x"}`)); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("settings the plugin refuses = %v, want InvalidInput", err)
	}
	denied := errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.Forbidden)
	if err := run(fakeTargets{err: denied}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a decision that refuses = %v, want Forbidden", err)
	}
}

func TestCheckPublicURL(t *testing.T) {
	for in, want := range map[string]string{
		"":                         "",
		"https://api.example":      "https://api.example",
		"https://api.example/":     "https://api.example",
		"http://127.0.0.1:8091":    "http://127.0.0.1:8091",
		"https://api.example:8443": "https://api.example:8443",
	} {
		if got, err := checkPublicURL(in); err != nil || got != want {
			t.Errorf("checkPublicURL(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"api.example", "ftp://api.example", "https://", "https://api.example/api", "https://api.example?x=1", "https://api.example?", "https://u:p@api.example", "https://api.example#x"} {
		if got, err := checkPublicURL(in); err == nil {
			t.Errorf("checkPublicURL(%q) = %q, want an error", in, got)
		}
	}
}
