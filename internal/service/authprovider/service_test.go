package authproviderservice_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	authproviderservice "github.com/lablup/backend.ai/internal/service/authprovider"
)

type fakeMethod struct {
	check               func(context.Context) error
	redirect, backchann bool
}

func (m fakeMethod) Check(ctx context.Context) error { return m.check(ctx) }
func (m fakeMethod) IsRedirect() bool                { return m.redirect }
func (m fakeMethod) HasBackchannelLogout() bool      { return m.backchann }

type fakeConfigurer struct {
	method       authproviderservice.Method
	err          error
	unregistered bool
}

func (c fakeConfigurer) Registered(string) bool { return !c.unregistered }

func (c fakeConfigurer) Configure(string, string, entityext.Settings, json.RawMessage) (authproviderservice.Method, error) {
	return c.method, c.err
}

type fakeTargets struct {
	target authprovider.TestTarget
	err    error
}

func (f fakeTargets) TestTarget(context.Context, entity.AuthProviderID) (authprovider.TestTarget, error) {
	return f.target, f.err
}

func newID() entity.AuthProviderID {
	return entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7()))
}

func ok(context.Context) error { return nil }

func run(t *testing.T, targets fakeTargets, cfg fakeConfigurer, timeout time.Duration) error {
	t.Helper()
	tester, err := authproviderservice.NewTester(targets, cfg, authproviderservice.Options{CheckTimeout: timeout})
	if err != nil {
		t.Fatal(err)
	}
	return tester.TestAuthProvider(t.Context(), newID())
}

func kindOf(err error) errcode.Kind {
	k, _ := errcode.KindOf(err)
	return k
}

func TestTheConnectionTest(t *testing.T) {
	targets := fakeTargets{target: authprovider.TestTarget{Kind: "oidc", Slug: "corp"}}
	if err := run(t, targets, fakeConfigurer{method: fakeMethod{check: ok}}, 0); err != nil {
		t.Errorf("a working instance: %v", err)
	}
	if err := run(t, targets, fakeConfigurer{unregistered: true, err: errors.New("unregistered")}, 0); kindOf(err) != errcode.InvalidInput {
		t.Errorf("an unregistered kind = %v, want InvalidInput", err)
	}
	if err := run(t, targets, fakeConfigurer{err: errors.New("bad settings")}, 0); kindOf(err) != errcode.InvalidInput {
		t.Errorf("a configuration the plugin refuses = %v, want InvalidInput", err)
	}
	failing := fakeMethod{check: func(context.Context) error { return errors.New("connection refused") }}
	err := run(t, targets, fakeConfigurer{method: failing}, 0)
	if kindOf(err) != errcode.BadGateway {
		t.Errorf("a failed check = %v, want BadGateway", err)
	}
	denied := errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.Forbidden)
	if err := run(t, fakeTargets{err: denied}, fakeConfigurer{method: fakeMethod{check: ok}}, 0); kindOf(err) != errcode.Forbidden {
		t.Errorf("a decision that refuses = %v, want Forbidden", err)
	}
}

func TestTheCheckEndsAtTheTimeout(t *testing.T) {
	targets := fakeTargets{target: authprovider.TestTarget{Kind: "oidc", Slug: "corp"}}
	slow := fakeMethod{check: func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}}
	if err := run(t, targets, fakeConfigurer{method: slow}, 10*time.Millisecond); kindOf(err) != errcode.BadGateway {
		t.Errorf("a check that outlasts the timeout = %v, want BadGateway", err)
	}
}

func TestNewRefusesMissingParts(t *testing.T) {
	cfg := fakeConfigurer{}
	if _, err := authproviderservice.NewTester(nil, cfg, authproviderservice.Options{}); err == nil {
		t.Error("no targets is accepted")
	}
	if _, err := authproviderservice.NewTester(fakeTargets{}, nil, authproviderservice.Options{}); err == nil {
		t.Error("no configurer is accepted")
	}
	if _, err := authproviderservice.NewTester(fakeTargets{}, cfg, authproviderservice.Options{CheckTimeout: -1}); err == nil {
		t.Error("a negative timeout is accepted")
	}
	if _, err := authproviderservice.NewAddresser(nil, authproviderservice.Options{}); err == nil {
		t.Error("no configurer is accepted by the addresser")
	}
}

func TestAddresses(t *testing.T) {
	settings, err := entityext.NewSettings([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	addresses := func(base string, cfg fakeConfigurer) authprovider.Addresses {
		a, err := authproviderservice.NewAddresser(cfg, authproviderservice.Options{CallbackBase: base})
		if err != nil {
			t.Fatal(err)
		}
		return a.Addresses("oidc", "corp sso", settings, nil)
	}
	const base = "https://api.example/api"
	got := addresses(base, fakeConfigurer{method: fakeMethod{check: ok, redirect: true, backchann: true}})
	want := authprovider.Addresses{
		Callback:          base + "/v2/auth/redirect/corp%20sso/callback",
		BackchannelLogout: base + "/v2/auth/redirect/corp%20sso/backchannel-logout",
	}
	if got != want {
		t.Errorf("a redirect method with a back-channel logout: %+v, want %+v", got, want)
	}
	if got := addresses(base, fakeConfigurer{method: fakeMethod{check: ok, redirect: true}}); got.Callback == "" || got.BackchannelLogout != "" {
		t.Errorf("a redirect method with no back-channel logout: %+v", got)
	}
	for name, cfg := range map[string]fakeConfigurer{
		"a credential method":     {method: fakeMethod{check: ok}},
		"an unregistered kind":    {unregistered: true, err: errors.New("unregistered")},
		"a refused configuration": {err: errors.New("bad")},
	} {
		if got := addresses(base, cfg); got != (authprovider.Addresses{}) {
			t.Errorf("%s has addresses: %+v", name, got)
		}
	}
	if got := addresses("", fakeConfigurer{method: fakeMethod{check: ok, redirect: true}}); got != (authprovider.Addresses{}) {
		t.Errorf("no public address has addresses: %+v", got)
	}
}
