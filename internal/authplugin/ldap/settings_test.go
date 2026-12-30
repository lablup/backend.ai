package ldap_test

import (
	"encoding/json"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/ldap"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

func TestSettingsRules(t *testing.T) {
	t.Parallel()
	shape := ldap.Provider{}.Descriptor().Settings
	ok := `{"url":"ldap://dir.example:389","base_dn":"dc=example,dc=org"}`
	if err := shape.Validate(json.RawMessage(ok)); err != nil {
		t.Fatalf("a valid setting: %v", err)
	}
	bad := map[string]string{
		"a plain http url":       `{"url":"http://dir.example","base_dn":"dc=x"}`,
		"a url with a path":      `{"url":"ldap://dir.example/dc=x","base_dn":"dc=x"}`,
		"no base dn":             `{"url":"ldap://dir.example","base_dn":" "}`,
		"a filter with no token": `{"url":"ldap://dir.example","base_dn":"dc=x","user_filter":"(uid=*)"}`,
		"a CA that is no PEM":    `{"url":"ldap://dir.example","base_dn":"dc=x","ca_cert":"nope"}`,
		"another subject":        `{"url":"ldap://dir.example","base_dn":"dc=x","subject_attribute":"dn"}`,
	}
	for name, raw := range bad {
		if err := shape.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func TestTheProviderNeedsAClient(t *testing.T) {
	t.Parallel()
	st, err := entityext.NewSettings([]byte(`{"url":"ldap://dir.example:389","base_dn":"dc=example,dc=org"}`))
	if err != nil {
		t.Fatal(err)
	}
	env := authplugintest.NewEnv()
	if _, err := (ldap.Provider{}).Configure(env.Env, authplugin.Config{Slug: "ldap", Settings: st}); err == nil {
		t.Error("Configure accepted a provider with no directory client")
	}
}
