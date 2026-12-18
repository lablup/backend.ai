package authplugintest_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
)

func TestTheFakeCredentialPluginPassesTheContract(t *testing.T) {
	users := map[string]string{
		"alice": "pw-alice", authplugintest.FakeBlockedUser: "pw-blocked",
		authplugintest.FakeDownUser: "pw-down", authplugintest.FakeCodeUser: "pw-coded",
	}
	authplugintest.RunCredential(t, authplugintest.CredentialCase{
		Instance: authplugintest.Instance{
			Provider: authplugintest.FakeCredential{}, Settings: authplugintest.FakeCredentialSettings(users),
			Secret: []byte(`{"bind_password":"bind-secret"}`),
		},
		Valid:       authplugin.Credential{Username: "alice", Password: "pw-alice"},
		Invalid:     authplugin.Credential{Username: "alice", Password: "wrong"},
		Unknown:     authplugin.Credential{Username: "nobody", Password: "pw-alice"},
		Rejected:    &authplugin.Credential{Username: authplugintest.FakeBlockedUser, Password: "pw-blocked"},
		Unavailable: &authplugin.Credential{Username: authplugintest.FakeDownUser, Password: "pw-down"},
		Input: &authplugintest.InputCase{
			Credential: authplugin.Credential{Username: authplugintest.FakeCodeUser, Password: "pw-coded"},
			Right:      map[string]string{"code": authplugintest.FakeCode},
			Wrong:      map[string]string{"code": "000000"},
		},
	})
}

func TestTheFakeRedirectPluginPassesTheContract(t *testing.T) {
	for _, usePost := range []bool{false, true} {
		name := "navigate"
		if usePost {
			name = "post form"
		}
		t.Run(name, func(t *testing.T) {
			callback := func(code string, method string) func(authplugin.Redirect) authplugin.CallbackRequest {
				return func(r authplugin.Redirect) authplugin.CallbackRequest {
					req := authplugin.CallbackRequest{Method: method, Carry: r.Carry, CallbackURL: "https://bai.example/api/v2/auth/redirect/test/callback"}
					if method == http.MethodPost {
						req.Form = url.Values{"code": {code}}
					} else {
						req.Query = url.Values{"code": {code}}
					}
					return req
				}
			}
			authplugintest.RunRedirect(t, authplugintest.RedirectCase{
				Instance: authplugintest.Instance{
					Provider: authplugintest.FakeRedirect{}, Settings: authplugintest.FakeRedirectSettings("https://idp.example/authorize", usePost),
				},
				Valid:    []func(authplugin.Redirect) authplugin.CallbackRequest{callback(authplugintest.FakeRedirectCode, http.MethodGet), callback(authplugintest.FakeRedirectCode, http.MethodPost)},
				Bad:      callback("wrong", http.MethodGet),
				Rejected: callback(authplugintest.FakeRedirectDenied, http.MethodGet),
				Optional: &authplugintest.OptionalCase{
					Alive:             authplugin.Session{Issuer: authplugintest.FakeIssuer, Subject: "sub-redirect", ExternalSessionRef: authplugintest.FakeRedirectSession, RefreshToken: "refresh-1"},
					Revoked:           authplugin.Session{Issuer: authplugintest.FakeIssuer, Subject: "sub-redirect", RefreshToken: authplugintest.FakeRevokedToken},
					Backchannel:       url.Values{"logout_token": {"good-logout"}},
					BackchannelEnds:   authplugin.BackchannelLogout{Issuer: authplugintest.FakeIssuer, Subject: "sub-redirect", ExternalSessionRef: authplugintest.FakeRedirectSession},
					BadBackchannel:    url.Values{"logout_token": {"bad"}},
					PostLogoutURL:     "https://bai.example/",
					WantLogoutContain: authplugintest.FakeRedirectSession,
				},
			})
		})
	}
}

func TestRegisterRefusesAKindTwice(t *testing.T) {
	r := authplugintest.Register(t, authplugintest.FakeCredential{}, authplugintest.FakeRedirect{})
	if got := r.Names(); len(got) != 2 {
		t.Fatalf("names = %v, want the two fake kinds", got)
	}
	if err := authplugin.Register(r, authplugintest.FakeCredential{}); err == nil {
		t.Fatal("registering a kind twice succeeded")
	}
}

func TestThePluginEnvReachesNoNetwork(t *testing.T) {
	env := authplugintest.NewEnv()
	if err := env.Validate(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://idp.example/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp, err := env.HTTPClient.Do(req); err == nil {
		defer func() { _ = resp.Body.Close() }()
		t.Fatal("the HTTP client of the test Env reached the network")
	}
	if _, err := env.Dialer.DialContext(t.Context(), "tcp", "idp.example:389"); err == nil {
		t.Fatal("the dialer of the test Env reached the network")
	}
}
