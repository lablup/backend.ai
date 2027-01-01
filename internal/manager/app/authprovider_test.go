package app

import (
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

func TestTheAuthProviderKindOfTheDomainIsTheKindOfThePlugins(t *testing.T) {
	t.Parallel()
	if authprovider.Kind != authplugin.Kind {
		t.Fatalf("authprovider.Kind = %q, authplugin.Kind = %q", authprovider.Kind, authplugin.Kind)
	}
}

func TestTheRegistriesHoldTheLoginMethodKinds(t *testing.T) {
	t.Parallel()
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

func TestAuthConfigurer(t *testing.T) {
	t.Parallel()
	reg := authplugintest.Register(t, authplugintest.FakeRedirect{}, authplugintest.FakeCredential{})
	c := authConfigurer{registry: reg, env: authplugintest.NewEnv().Env}
	redirect, err := entityext.NewSettings(authplugintest.FakeRedirectSettings("https://idp.example/authorize", false))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := entityext.NewSettings(authplugintest.FakeCredentialSettings(map[string]string{"a": "b"}))
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.Configure(string(authplugintest.FakeRedirectName), "corp", redirect, nil)
	if err != nil || !m.IsRedirect() || !m.HasBackchannelLogout() {
		t.Errorf("a redirect method with a back-channel logout = %+v, %v", m, err)
	}
	if err := m.Check(t.Context()); err != nil {
		t.Errorf("Check() = %v", err)
	}
	m, err = c.Configure(string(authplugintest.FakeCredentialName), "corp", credential, nil)
	if err != nil || m.IsRedirect() || m.HasBackchannelLogout() {
		t.Errorf("a credential method = %+v, %v", m, err)
	}
	if err := m.Check(t.Context()); err != nil {
		t.Errorf("Check() = %v", err)
	}
	if c.Registered("tape") || !c.Registered(string(authplugintest.FakeRedirectName)) {
		t.Error("Registered() does not follow the registry")
	}
	if _, err := c.Configure("tape", "corp", credential, nil); err == nil {
		t.Error("an unregistered kind is configured")
	}
	if _, err := c.Configure(string(authplugintest.FakeRedirectName), "corp", credential, nil); err == nil {
		t.Error("settings the plugin refuses are accepted")
	}
	empty, err := entityext.NewSettings([]byte(`{"users":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	m, err = c.Configure(string(authplugintest.FakeCredentialName), "corp", empty, nil)
	if err != nil || m.Check(t.Context()) == nil {
		t.Errorf("a failed check = %v, want an error", err)
	}
}

func TestCallbackBase(t *testing.T) {
	t.Parallel()
	if got := callbackBase(""); got != "" {
		t.Errorf("callbackBase(\"\") = %q", got)
	}
	if got := callbackBase("https://api.example"); got != "https://api.example"+apiPrefix {
		t.Errorf("callbackBase() = %q", got)
	}
}

func TestCheckPublicURL(t *testing.T) {
	t.Parallel()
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
