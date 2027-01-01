package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/oauth2"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
)

// instanceSpec is the kind, the slug, and the settings and the secret JSON of a test instance.
type instanceSpec struct {
	kind, slug, settings, secret string
}

func instanceOf(t *testing.T, spec instanceSpec) login.Instance {
	t.Helper()
	s, err := entityext.NewSettings([]byte(spec.settings))
	if err != nil {
		t.Fatal(err)
	}
	inst := login.Instance{ID: entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7())), Slug: spec.slug, Kind: spec.kind, Enabled: true, Settings: s}
	if spec.secret != "" {
		inst.Secret = json.RawMessage(spec.secret)
	}
	return inst
}

func TestAnOIDCInstanceOpensAsARedirectMethodWithLogouts(t *testing.T) {
	t.Parallel()
	idp := authplugintest.NewFakeIdP(t, authplugintest.NewEnv().Clock, "bai", "client-secret")
	env := authplugintest.NewEnv().Env
	env.HTTPClient = idp.Client()
	reg := authplugintest.Register(t, oidc.Provider{}, oauth2.Provider{})
	methods := loginMethods{registry: reg, env: env}
	inst := instanceOf(t, instanceSpec{"oidc", "corp", `{"issuer":"` + idp.Issuer + `","client_id":"bai","allow_insecure_http":true}`, `{"client_secret":"client-secret"}`})
	m, err := methods.Open(inst)
	if err != nil {
		t.Fatal(err)
	}
	if m.Form() != login.FormRedirect {
		t.Fatalf("form = %v", m.Form())
	}
	rm, ok := m.(login.RedirectMethod)
	if !ok {
		t.Fatalf("%T is no login.RedirectMethod", m)
	}
	if _, ok := m.(login.Logouter); !ok {
		t.Error("an oidc method has no logout address")
	}
	if _, ok := m.(login.BackchannelLogouter); !ok {
		t.Error("an oidc method has no back-channel logout")
	}
	begun, err := rm.Begin(t.Context(), "state-1", "https://bai.example/api/v2/auth/redirect/corp/callback")
	redirect := begun.Redirect
	if err != nil || !strings.HasPrefix(redirect.URL, idp.AuthorizationURL()) || len(redirect.Carry) == 0 {
		t.Fatalf("begin = %+v, %v", redirect, err)
	}
	q := idp.Authorize(t, redirect.URL, authplugintest.IdPUser{Sub: "alice", Username: "alice", Email: "alice@example.com", EmailVerified: true})
	v, err := rm.Callback(t.Context(), login.CallbackRequest{Method: http.MethodGet, Query: q, CallbackURL: "https://bai.example/api/v2/auth/redirect/corp/callback", Carry: redirect.Carry})
	if err != nil || v.Failure != nil || v.Identity.Subject != "alice" || v.Identity.Issuer != idp.Issuer || v.Identity.Profile.Email != "alice@example.com" || v.Session.IDToken == "" {
		t.Fatalf("callback = %+v, %v", v, err)
	}
	// A wrong state is a callback of another login: the carry does not match.
	bad, err := rm.Callback(t.Context(), login.CallbackRequest{Method: http.MethodGet, Query: url.Values{"code": {"x"}, "state": {"x"}}, Carry: redirect.Carry})
	if err != nil || bad.Failure == nil || bad.Failure.Class != login.FailureInvalidCredentials {
		t.Errorf("a callback with a wrong code = %+v, %v", bad, err)
	}
}

func TestAnOAuth2InstanceOpensAsARedirectMethodWithoutLogouts(t *testing.T) {
	t.Parallel()
	idp := authplugintest.NewFakeIdP(t, authplugintest.NewEnv().Clock, "bai", "client-secret")
	env := authplugintest.NewEnv().Env
	env.HTTPClient = idp.Client()
	reg := authplugintest.Register(t, oidc.Provider{}, oauth2.Provider{})
	settings := `{"authorization_url":"` + idp.AuthorizationURL() + `","token_url":"` + idp.TokenURL() + `","userinfo_url":"` + idp.UserinfoURL() + `","client_id":"bai","allow_insecure_http":true}`
	m, err := (loginMethods{registry: reg, env: env}).Open(instanceOf(t, instanceSpec{"oauth2", "git", settings, `{"client_secret":"client-secret"}`}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.(login.RedirectMethod); !ok {
		t.Fatalf("%T is no login.RedirectMethod", m)
	}
	if _, ok := m.(login.Logouter); ok {
		t.Error("an oauth2 method has a logout address")
	}
	if _, ok := m.(login.BackchannelLogouter); ok {
		t.Error("an oauth2 method has a back-channel logout")
	}
}

func TestThePasswordMethodIsNoRedirectMethod(t *testing.T) {
	t.Parallel()
	reg := authplugintest.Register(t, &passwordProvider{users: usersByName{}})
	m, err := (loginMethods{registry: reg, env: authplugintest.NewEnv().Env}).Open(login.Instance{Slug: "password", Kind: "password"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.(login.RedirectMethod); ok {
		t.Error("the password method is a redirect method")
	}
}

func TestTheSettingsOfARedirectKindAreChecked(t *testing.T) {
	t.Parallel()
	for kind, provider := range map[string]authplugin.Provider{"oidc": oidc.Provider{}, "oauth2": oauth2.Provider{}} {
		settings := provider.Descriptor().Settings
		for name, raw := range map[string]string{
			"empty":    `{}`,
			"unknown":  `{"issuer":"https://idp.example","client_id":"c","other":1}`,
			"not http": `{"issuer":"ftp://idp.example","authorization_url":"ftp://a","token_url":"ftp://t","userinfo_url":"ftp://u","client_id":"c"}`,
		} {
			if err := settings.Validate(json.RawMessage(raw)); err == nil {
				t.Errorf("%s %s: the settings were accepted", kind, name)
			}
		}
	}
	if err := (oidc.Provider{}).Descriptor().Settings.Validate(json.RawMessage(`{"issuer":"https://idp.example","client_id":"c","scopes":["profile"]}`)); err == nil {
		t.Error("the scopes of an oidc instance without openid were accepted")
	}
	httpIssuer := `{"issuer":"http://idp.local","client_id":"c"}`
	if err := (oidc.Provider{}).Descriptor().Settings.Validate(json.RawMessage(httpIssuer)); err == nil {
		t.Error("an http issuer was accepted without allow_insecure_http")
	}
	if err := (oidc.Provider{}).Descriptor().Settings.Validate(json.RawMessage(`{"issuer":"http://idp.local","client_id":"c","allow_insecure_http":true}`)); err != nil {
		t.Errorf("an http issuer with allow_insecure_http: %v", err)
	}
	if err := (oidc.Provider{}).Descriptor().Settings.Validate(json.RawMessage(`{"issuer":"https://idp.example","client_id":"c","response_mode":"form_post"}`)); err != nil {
		t.Errorf("a right oidc settings: %v", err)
	}
}

func TestTheOpenedMethodIsKeptUntilItsConfigurationChanges(t *testing.T) {
	t.Parallel()
	idp := authplugintest.NewFakeIdP(t, authplugintest.NewEnv().Clock, "bai", "client-secret")
	env := authplugintest.NewEnv().Env
	env.HTTPClient = idp.Client()
	methods := loginMethods{registry: authplugintest.Register(t, oidc.Provider{}), env: env, cache: newMethodCache()}
	settings := `{"issuer":"` + idp.Issuer + `","client_id":"bai","allow_insecure_http":true}`
	inst := instanceOf(t, instanceSpec{"oidc", "corp", settings, `{"client_secret":"client-secret"}`})
	first, err := methods.Open(inst)
	if err != nil {
		t.Fatal(err)
	}
	second, err := methods.Open(inst)
	if err != nil || first != second {
		t.Fatalf("the same configuration opened a new method: %v", err)
	}
	for range 2 {
		m, _ := methods.Open(inst)
		rm := m.(login.RedirectMethod)
		if _, err := rm.Begin(t.Context(), "s", "https://bai.example/cb"); err != nil {
			t.Fatal(err)
		}
	}
	if n := idp.Hits("/.well-known/openid-configuration"); n != 1 {
		t.Errorf("two requests read the discovery document %d times, want 1", n)
	}
	changed := instanceOf(t, instanceSpec{"oidc", "corp", settings, `{"client_secret":"another"}`})
	changed.ID = inst.ID
	third, err := methods.Open(changed)
	if err != nil || third == first {
		t.Errorf("a changed secret kept the old method: %v", err)
	}
}

func TestTheIdentityResolverLinksAndTellsADeniedLink(t *testing.T) {
	t.Parallel()
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	provider := entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7()))
	got, err := (identityResolver{store: fakeResolver{}}).Link(t.Context(), provider, login.External{Issuer: "i", Subject: "s"}, user)
	if err != nil || got.Kind != login.ResolvedUser || got.UserID != user {
		t.Errorf("link = %+v, %v", got, err)
	}
	got, err = (identityResolver{store: fakeResolver{err: useridentity.ErrDenied}}).Link(t.Context(), provider, login.External{}, user)
	if err != nil || got.Kind != login.ResolvedDenied {
		t.Errorf("a denied link = %+v, %v", got, err)
	}
	if _, err := (identityResolver{store: fakeResolver{err: context.DeadlineExceeded}}).Link(t.Context(), provider, login.External{}, user); err == nil {
		t.Error("an error of the store was told as a resolution")
	}
}
