package app_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/worker/app"
)

func TestTheRecheckConfiguresTheKindOIDCAsARefresher(t *testing.T) {
	kinds, err := app.RecheckKinds()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"ldap", "webhook", "oidc", "oauth2"} {
		if _, ok := kinds.Get(entityext.Name(name)); !ok {
			t.Errorf("the kind %s is not registered for the recheck", name)
		}
	}
	idp := authplugintest.NewFakeIdP(t, authplugintest.NewEnv().Clock, "bai", "secret")
	env := authplugintest.NewEnv().Env
	env.HTTPClient = idp.Client()
	ext, _ := kinds.Get("oidc")
	settings, err := entityext.NewSettings([]byte(`{"issuer":"` + idp.Issuer + `","client_id":"bai","allow_insecure_http":true}`))
	if err != nil {
		t.Fatal(err)
	}
	m, err := ext.Spec.Provider.Configure(env, authplugin.Config{Slug: "corp", Settings: settings, Secret: []byte(`{"client_secret":"secret"}`)})
	if err != nil {
		t.Fatal(err)
	}
	r, ok := m.(authplugin.Refresher)
	if !ok {
		t.Fatalf("%T is no Refresher: the recheck skips the kind", m)
	}
	// The IdP does not know the token: the answer is a verdict of the recheck, not a panic or an
	// error of another class.
	_, err = r.Refresh(t.Context(), authplugin.Session{Issuer: idp.Issuer, Subject: "alice", RefreshToken: "unknown"})
	if c := classify.Classify(err); c != classify.ClassRevoked && c != classify.ClassUndecided && c != classify.ClassUnavailable {
		t.Errorf("Refresh of an unknown token is %s (%v)", c, err)
	}
}
