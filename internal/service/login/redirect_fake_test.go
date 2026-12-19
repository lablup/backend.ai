package loginservice_test

import (
	"context"
	"net/url"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/authplugintest"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/oidc"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// pluginMethod adapts a plugin to the login method the service calls, as manager/app does.
func pluginMethod(m authplugin.Method) login.Method {
	rm := m.(authplugin.RedirectMethod)
	return redirectAdapter{rm: rm}
}

type redirectAdapter struct{ rm authplugin.RedirectMethod }

func (redirectAdapter) Form() login.Form { return login.FormRedirect }

func (redirectAdapter) Authenticate(context.Context, string, string) (login.Verdict, error) {
	return login.Verdict{}, nil
}

func (redirectAdapter) Continue(context.Context, []byte, map[string]string) (login.Verdict, error) {
	return login.Verdict{}, nil
}

func failureOf(err error) (*login.Failure, error) {
	switch classify.Classify(err) {
	case classify.ClassInvalidCredentials:
		return &login.Failure{Class: login.FailureInvalidCredentials}, nil
	case classify.ClassRejected:
		return &login.Failure{Class: login.FailureRejected}, nil
	case classify.ClassUnavailable:
		return &login.Failure{Class: login.FailureUnavailable, Err: err}, nil
	case classify.ClassInputRequired, classify.ClassRevoked, classify.ClassUndecided, classify.ClassOther:
	}
	return nil, err
}

func (a redirectAdapter) Begin(ctx context.Context, state, callbackURL string) (login.BeginVerdict, error) {
	r, err := a.rm.Begin(ctx, authplugin.BeginRequest{State: state, CallbackURL: callbackURL})
	if err != nil {
		f, err := failureOf(err)
		return login.BeginVerdict{Failure: f}, err
	}
	return login.BeginVerdict{Redirect: login.Redirect{URL: r.URL, Carry: r.Carry}}, nil
}

func (a redirectAdapter) Callback(ctx context.Context, req login.CallbackRequest) (login.CallbackVerdict, error) {
	as, err := a.rm.HandleCallback(ctx, authplugin.CallbackRequest{Method: req.Method, Query: req.Query, Form: req.Form, CallbackURL: req.CallbackURL, Carry: req.Carry})
	if err != nil {
		f, err := failureOf(err)
		return login.CallbackVerdict{Failure: f}, err
	}
	return login.CallbackVerdict{
		Identity: login.External{
			Issuer: as.Issuer, Subject: as.Subject, RefreshToken: as.RefreshToken, ACR: as.ACR,
			Profile: login.ExternalProfile{Username: as.Profile.Username, Email: as.Profile.Email},
		},
		Session: login.ExternalSession{SessionRef: as.ExternalSessionRef, IDToken: as.IDToken},
	}, nil
}

func (a redirectAdapter) LogoutURL(ctx context.Context, req login.LogoutRequest) (string, error) {
	return a.rm.(authplugin.Logouter).LogoutURL(ctx, authplugin.LogoutRequest{
		Session: authplugin.Session{IDToken: req.IDToken}, PostLogoutURL: req.PostLogoutURL,
	})
}

func (a redirectAdapter) VerifyBackchannelLogout(ctx context.Context, form url.Values) (login.BackchannelVerdict, error) {
	got, err := a.rm.(authplugin.BackchannelLogouter).VerifyBackchannelLogout(ctx, authplugin.BackchannelRequest{Form: form})
	if err != nil {
		f, err := failureOf(err)
		return login.BackchannelVerdict{Failure: f}, err
	}
	return login.BackchannelVerdict{Logout: login.BackchannelLogout{Issuer: got.Issuer, Subject: got.Subject, SessionRef: got.ExternalSessionRef}, Forget: got.Forget}, nil
}

// oidcIdP is an OIDC instance of the world with an IdP of its own, and the user alice linked.
type oidcIdP struct {
	idp  *authplugintest.FakeIdP
	inst login.Instance
	user entity.UserID
}

// addOIDC adds an oidc instance with the slug on a new IdP and links the IdP user `sub` to a new user.
func (w *world) addOIDC(t *testing.T, slug, sub string, mod func(*login.Facts)) oidcIdP {
	t.Helper()
	o := w.addOIDCInstance(t, slug)
	user := w.addUser(t, "user-"+sub, "pw", mod)
	w.store.identities[o.inst.ID.String()+"|"+o.idp.Issuer+"|"+sub] = user
	o.user = user
	return o
}

// addOIDCInstance adds an oidc instance with the slug on a new IdP, with no linked user.
func (w *world) addOIDCInstance(t *testing.T, slug string) oidcIdP {
	t.Helper()
	idp := authplugintest.NewFakeIdP(t, w.env.Clock, "bai-"+slug, "secret-"+slug)
	env := w.env.Env
	env.HTTPClient = idp.Client()
	m, err := oidc.NewMethod(env, oidc.Config{Issuer: idp.Issuer, ClientID: idp.ClientID, ClientSecret: idp.ClientSecret, Scopes: oidc.DefaultScopes(), AllowInsecureHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	w.methods.plugins[slug] = m
	settings, err := entityext.NewSettings([]byte(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	inst := login.Instance{ID: entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7())), Slug: slug, Name: slug, Kind: "oidc", Enabled: true, Settings: settings}
	w.store.instances = append(w.store.instances, inst)
	return oidcIdP{idp: idp, inst: inst}
}

// setIdPRequiresSecondFactor makes the instance ask every user of its logins for the second factor.
func (w *world) setIdPRequiresSecondFactor(o oidcIdP) {
	for i := range w.store.instances {
		if w.store.instances[i].ID == o.inst.ID {
			w.store.instances[i].RequireSecondFactor = true
		}
	}
}

// allowACR puts the ACR in the allow list of the instance.
func (w *world) allowACR(o oidcIdP, acr string) {
	for i := range w.store.instances {
		if w.store.instances[i].ID == o.inst.ID {
			w.store.instances[i].AllowedACRs = append(w.store.instances[i].AllowedACRs, acr)
		}
	}
}

// setTOTPActivated marks the user as one that enrolled a TOTP key.
func (w *world) setTOTPActivated(id entity.UserID) {
	for i := range w.store.users {
		if w.store.users[i].facts.ID == id {
			w.store.users[i].facts.TOTPActivated = true
		}
	}
}
