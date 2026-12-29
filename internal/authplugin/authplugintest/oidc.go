package authplugintest

import (
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
)

// NewOIDCMethod returns the method of one oidc instance on idp. It is env with the HTTP client
// of idp.
func NewOIDCMethod(t testing.TB, env authplugin.Env, idp *FakeIdP) authplugin.Method {
	t.Helper()
	env.HTTPClient = idp.Client()
	m, err := oidc.NewMethod(env, oidc.Config{
		Issuer: idp.Issuer, ClientID: idp.ClientID, ClientSecret: idp.ClientSecret,
		Scopes: oidc.DefaultScopes(), AllowInsecureHTTP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}
