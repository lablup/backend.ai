package authplugintest

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Instance is the configuration of a working instance of a plugin.
type Instance struct {
	Provider authplugin.Provider
	// Slug is the slug of the instance. Default `test`.
	Slug string
	// Settings is a valid `settings` JSON object.
	Settings json.RawMessage
	// Secret is a valid `secret` JSON object. Nil for a kind with no secret.
	Secret json.RawMessage
	// Env is the Env the plugin gets. Default NewEnv().
	Env *Env
}

// checkProvider runs the checks every kind shares and returns the configured Method.
func checkProvider(t *testing.T, in Instance) (authplugin.Method, Env) {
	t.Helper()
	d := in.Provider.Descriptor()
	if _, err := entityext.ParseName(string(d.Name)); err != nil {
		t.Errorf("Descriptor.Name %q is not an entity extension name: %v", d.Name, err)
	}
	if d.Settings == nil {
		t.Fatalf("Descriptor.Settings of %s is nil", d.Name)
	}
	r := authplugin.NewRegistry()
	if err := authplugin.Register(r, in.Provider); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if err := authplugin.Register(r, in.Provider); err == nil {
		t.Errorf("Register of %s twice succeeded, want a duplicate name error", d.Name)
	}
	if _, err := r.Validate(errcode.Create, d.Name, in.Settings, in.Secret); err != nil {
		t.Fatalf("the Descriptor shapes refuse the settings of the working instance: %v", err)
	}
	if _, err := r.Validate(errcode.Create, d.Name, json.RawMessage(`{"no_such_field_in_the_shape":1}`), nil); err == nil {
		t.Errorf("the settings shape of %s accepts an unknown field", d.Name)
	}
	if d.Secret == nil && in.Secret != nil {
		t.Errorf("the instance has a secret and %s declares no secret shape", d.Name)
	}
	env := NewEnv()
	if in.Env != nil {
		env = *in.Env
	}
	settings, err := entityext.NewSettings(in.Settings)
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	slug := in.Slug
	if slug == "" {
		slug = "test"
	}
	m, err := in.Provider.Configure(env.Env, authplugin.Config{Slug: slug, Settings: settings, Secret: in.Secret})
	if err != nil {
		t.Fatalf("Configure: %v", err)
	}
	if m == nil {
		t.Fatal("Configure returned a nil Method")
	}
	if _, err := authplugin.FormOf(m); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Provider.Configure(authplugin.Env{}, authplugin.Config{Slug: slug, Settings: settings, Secret: in.Secret}); err == nil {
		t.Errorf("Configure with an empty Env succeeded, want an error")
	}
	return m, env
}

// CredentialCase is the input of RunCredential.
type CredentialCase struct {
	Instance
	// Valid verifies. Invalid is a wrong password of a known user. Unknown is a user that does
	// not exist. Invalid and Unknown must give the same class of error.
	Valid, Invalid, Unknown authplugin.Credential
	// Rejected, when set, is a credential the IdP refuses (a blocked account).
	Rejected *authplugin.Credential
	// Unavailable, when set, is a credential that makes the IdP unreachable.
	Unavailable *authplugin.Credential
	// Input, when set, is a credential that needs more input and the input that completes it.
	Input *InputCase
}

// InputCase is a login that asks for more input.
type InputCase struct {
	Credential authplugin.Credential
	// Right completes the login. Wrong does not.
	Right, Wrong map[string]string
}

// RunCredential checks a plugin that is a CredentialMethod.
func RunCredential(t *testing.T, c CredentialCase) {
	t.Helper()
	m, env := checkProvider(t, c.Instance)
	cm, ok := m.(authplugin.CredentialMethod)
	if !ok {
		t.Fatalf("the Method of %s is not a CredentialMethod", c.Provider.Descriptor().Name)
	}
	ctx := t.Context()
	if err := cm.Check(ctx); err != nil {
		t.Errorf("Check of a working instance: %v", err)
	}

	got, err := cm.Authenticate(ctx, c.Valid)
	if err != nil {
		t.Fatalf("Authenticate of a valid credential: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Errorf("the Assertion of a valid credential: %v", err)
	}
	again, err := cm.Authenticate(ctx, c.Valid)
	if err != nil || again.Issuer != got.Issuer || again.Subject != got.Subject {
		t.Errorf("a second login gives (%q, %q, %v), want the same issuer and subject (%q, %q)", again.Issuer, again.Subject, err, got.Issuer, got.Subject)
	}

	_, invalidErr := cm.Authenticate(ctx, c.Invalid)
	_, unknownErr := cm.Authenticate(ctx, c.Unknown)
	if class := classify.Classify(invalidErr); class != classify.ClassInvalidCredentials {
		t.Errorf("a wrong password is %s (%v), want invalid_credentials", class, invalidErr)
	}
	if class := classify.Classify(unknownErr); class != classify.ClassInvalidCredentials {
		t.Errorf("an unknown user is %s (%v), want invalid_credentials: it must not differ from a wrong password", class, unknownErr)
	}
	if c.Rejected != nil {
		_, err := cm.Authenticate(ctx, *c.Rejected)
		if class := classify.Classify(err); class != classify.ClassRejected {
			t.Errorf("a rejected account is %s (%v), want rejected", class, err)
		}
	}
	if c.Unavailable != nil {
		_, err := cm.Authenticate(ctx, *c.Unavailable)
		if class := classify.Classify(err); class != classify.ClassUnavailable {
			t.Errorf("an unreachable IdP is %s (%v), want unavailable", class, err)
		}
	}
	if c.Input != nil {
		runInput(t, cm, *c.Input)
	}
	for _, secret := range []string{c.Valid.Password, c.Invalid.Password} {
		if secret != "" && strings.Contains(env.Log.Text(), secret) {
			t.Errorf("the plugin logged a password")
		}
	}
}

func runInput(t *testing.T, cm authplugin.CredentialMethod, in InputCase) {
	t.Helper()
	ctx := t.Context()
	_, err := cm.Authenticate(ctx, in.Credential)
	need, ok := classify.AsInputRequired(err)
	if classify.Classify(err) != classify.ClassInputRequired || !ok {
		t.Fatalf("a login that needs input is %s (%v), want input_required", classify.Classify(err), err)
	}
	if len(need.Fields) == 0 {
		t.Error("InputRequired asks for no field")
	}
	for _, f := range need.Fields {
		if f.Name == "" {
			t.Error("a field of InputRequired has no name")
		}
	}
	if _, err := cm.Continue(ctx, authplugin.Continuation{Carry: need.Carry, Inputs: in.Wrong}); classify.Classify(err) != classify.ClassInvalidCredentials {
		t.Errorf("Continue with a wrong input is %s (%v), want invalid_credentials", classify.Classify(err), err)
	}
	got, err := cm.Continue(ctx, authplugin.Continuation{Carry: need.Carry, Inputs: in.Right})
	if err != nil {
		t.Fatalf("Continue with the right input: %v", err)
	}
	if err := got.Validate(); err != nil {
		t.Errorf("the Assertion after Continue: %v", err)
	}
}

// RedirectCase is the input of RunRedirect.
type RedirectCase struct {
	Instance
	// CallbackURL is the callback address of the instance. Default
	// `https://bai.example/api/v2/auth/redirect/test/callback`.
	CallbackURL string
	// Valid makes the callback that verifies from what Begin returned, for each HTTP method the
	// plugin accepts (GET and POST for SAML). Bad makes a callback that does not verify.
	Valid []func(authplugin.Redirect) authplugin.CallbackRequest
	Bad   func(authplugin.Redirect) authplugin.CallbackRequest
	// Rejected, when set, makes a callback the IdP refuses (`access_denied`).
	Rejected func(authplugin.Redirect) authplugin.CallbackRequest
	// Optional, when set, runs the optional contracts the Method implements.
	Optional *OptionalCase
}

// OptionalCase is the input of the optional contracts of a redirect method.
type OptionalCase struct {
	// Refresher accepts Alive and answers ErrRevoked for Revoked.
	Alive, Revoked authplugin.Session
	// BackchannelLogouter verifies Backchannel and ends the session of BackchannelEnds. It does
	// not verify BadBackchannel.
	Backchannel     url.Values
	BackchannelEnds authplugin.BackchannelLogout
	BadBackchannel  url.Values
	// Logouter is given Alive and PostLogoutURL; its address contains WantLogoutContain.
	PostLogoutURL     string
	WantLogoutContain string
}

// RunRedirect checks a plugin that is a RedirectMethod.
func RunRedirect(t *testing.T, c RedirectCase) {
	t.Helper()
	m, _ := checkProvider(t, c.Instance)
	rm, ok := m.(authplugin.RedirectMethod)
	if !ok {
		t.Fatalf("the Method of %s is not a RedirectMethod", c.Provider.Descriptor().Name)
	}
	ctx := t.Context()
	if err := rm.Check(ctx); err != nil {
		t.Errorf("Check of a working instance: %v", err)
	}
	callback := c.CallbackURL
	if callback == "" {
		callback = "https://bai.example/api/v2/auth/redirect/test/callback"
	}
	const state = "state-value-0123456789"
	begin, err := rm.Begin(ctx, authplugin.BeginRequest{State: state, CallbackURL: callback})
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	if err := begin.Validate(); err != nil {
		t.Fatalf("the Redirect of Begin: %v", err)
	}
	if !redirectCarries(begin, state) {
		t.Errorf("the Redirect of Begin does not carry the state: the IdP could not send it back")
	}
	for i, valid := range c.Valid {
		req := valid(begin)
		got, err := rm.HandleCallback(ctx, req)
		if err != nil {
			t.Errorf("HandleCallback %d (%s): %v", i, req.Method, err)
			continue
		}
		if err := got.Validate(); err != nil {
			t.Errorf("the Assertion of callback %d (%s): %v", i, req.Method, err)
		}
	}
	if c.Bad != nil {
		_, err := rm.HandleCallback(ctx, c.Bad(begin))
		if class := classify.Classify(err); class != classify.ClassInvalidCredentials {
			t.Errorf("a callback that does not verify is %s (%v), want invalid_credentials", class, err)
		}
	}
	if c.Rejected != nil {
		_, err := rm.HandleCallback(ctx, c.Rejected(begin))
		if class := classify.Classify(err); class != classify.ClassRejected {
			t.Errorf("a callback the IdP refuses is %s (%v), want rejected", class, err)
		}
	}
	if c.Optional != nil {
		runOptional(t, m, *c.Optional)
	}
}

func redirectCarries(r authplugin.Redirect, state string) bool {
	if r.PostForm != nil {
		for _, v := range r.PostForm.Fields {
			if v == state {
				return true
			}
		}
		return false
	}
	u, err := url.Parse(r.URL)
	if err != nil {
		return false
	}
	return u.Query().Get("state") == state
}

func runOptional(t *testing.T, m authplugin.Method, o OptionalCase) {
	t.Helper()
	ctx := t.Context()
	if r, ok := m.(authplugin.Refresher); ok {
		if _, err := r.Refresh(ctx, o.Alive); err != nil {
			t.Errorf("Refresh of a live session: %v", err)
		}
		if _, err := r.Refresh(ctx, authplugin.Session{Issuer: o.Alive.Issuer, Subject: o.Alive.Subject}); err != nil && classify.Classify(err) != classify.ClassUndecided {
			t.Errorf("Refresh of an identity with no login session is %s (%v), want undecided or no error", classify.Classify(err), err)
		}
		if _, err := r.Refresh(ctx, o.Revoked); classify.Classify(err) != classify.ClassRevoked {
			t.Errorf("Refresh of a revoked account is %s (%v), want revoked", classify.Classify(err), err)
		}
	}
	if l, ok := m.(authplugin.Logouter); ok {
		got, err := l.LogoutURL(ctx, authplugin.LogoutRequest{Session: o.Alive, PostLogoutURL: o.PostLogoutURL})
		if err != nil {
			t.Errorf("LogoutURL: %v", err)
		}
		if got != "" {
			if _, err := url.Parse(got); err != nil {
				t.Errorf("LogoutURL %q is not an address: %v", got, err)
			}
		}
		if o.WantLogoutContain != "" && !strings.Contains(got, o.WantLogoutContain) {
			t.Errorf("LogoutURL %q does not contain %q", got, o.WantLogoutContain)
		}
	}
	if b, ok := m.(authplugin.BackchannelLogouter); ok {
		got, err := b.VerifyBackchannelLogout(ctx, authplugin.BackchannelRequest{Form: o.Backchannel})
		// Forget is a function and is not compared.
		if err != nil || got.Issuer != o.BackchannelEnds.Issuer || got.Subject != o.BackchannelEnds.Subject || got.ExternalSessionRef != o.BackchannelEnds.ExternalSessionRef {
			t.Errorf("VerifyBackchannelLogout = %+v, %v, want %+v", got, err, o.BackchannelEnds)
		}
		if _, err := b.VerifyBackchannelLogout(ctx, authplugin.BackchannelRequest{Form: o.BadBackchannel}); classify.Classify(err) != classify.ClassInvalidCredentials {
			t.Errorf("VerifyBackchannelLogout of a call that does not verify is %s (%v), want invalid_credentials", classify.Classify(err), err)
		}
	}
}
