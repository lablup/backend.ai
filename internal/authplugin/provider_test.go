package authplugin_test

import (
	"context"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
)

type bareMethod struct{}

func (bareMethod) Check(context.Context) error { return nil }

type bothMethod struct{ bareMethod }

func (bothMethod) Form() authplugin.CredentialForm { return authplugin.CredentialForm{} }

func (bothMethod) Authenticate(context.Context, authplugin.Credential) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, nil
}

func (bothMethod) Continue(context.Context, authplugin.Continuation) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, nil
}

func (bothMethod) Begin(context.Context, authplugin.BeginRequest) (authplugin.Redirect, error) {
	return authplugin.Redirect{}, nil
}

func (bothMethod) HandleCallback(context.Context, authplugin.CallbackRequest) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, nil
}

func TestAMethodIsExactlyOneForm(t *testing.T) {
	env := authplugintest.NewEnv()
	cred, err := authplugintest.FakeCredential{}.Configure(env.Env, authplugin.Config{Settings: mustSettings(t, authplugintest.FakeCredentialSettings(map[string]string{"a": "b"}))})
	if err != nil {
		t.Fatal(err)
	}
	redirect, err := authplugintest.FakeRedirect{}.Configure(env.Env, authplugin.Config{Settings: mustSettings(t, authplugintest.FakeRedirectSettings("https://idp.example/", false))})
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		m    authplugin.Method
		want authplugin.Form
		ok   bool
	}{
		"credential": {cred, authplugin.FormCredential, true},
		"redirect":   {redirect, authplugin.FormRedirect, true},
		"none":       {bareMethod{}, "", false},
		"two":        {bothMethod{}, "", false},
	} {
		got, err := authplugin.FormOf(tc.m)
		if (err == nil) != tc.ok || got != tc.want {
			t.Errorf("%s: FormOf = %q, %v, want %q ok %v", name, got, err, tc.want, tc.ok)
		}
	}
}

func TestAnEnvNeedsEveryMember(t *testing.T) {
	full := authplugintest.NewEnv().Env
	if err := full.Validate(); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*authplugin.Env){
		"http client": func(e *authplugin.Env) { e.HTTPClient = nil },
		"dialer":      func(e *authplugin.Env) { e.Dialer = nil },
		"rand":        func(e *authplugin.Env) { e.Rand = nil },
		"clock":       func(e *authplugin.Env) { e.Clock = nil },
		"logger":      func(e *authplugin.Env) { e.Logger = nil },
	} {
		e := full
		mutate(&e)
		if err := e.Validate(); err == nil {
			t.Errorf("an Env with no %s is valid", name)
		}
	}
}

func TestRegisterUsesTheDescriptor(t *testing.T) {
	r := authplugintest.Register(t, authplugintest.FakeCredential{})
	e, ok := r.Get(authplugintest.FakeCredentialName)
	if !ok || e.Spec.Provider == nil || e.Secret == nil {
		t.Fatalf("registered extension = %+v, %v, want the provider and its secret shape", e, ok)
	}
	if r.Kind() != authplugin.Kind {
		t.Errorf("kind = %q, want %q", r.Kind(), authplugin.Kind)
	}
	if err := authplugin.Register(r, nil); err == nil {
		t.Error("registering a nil Provider succeeded")
	}
}
