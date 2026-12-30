// Package loginmethodtest adapts login method plugins to the login methods the login service
// calls, so a test of the service runs a real plugin without importing the plugin contract.
package loginmethodtest

import (
	"context"
	"net/url"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// Redirect adapts a redirect method plugin to the login method the service calls, as manager/app
// does.
func Redirect(m authplugin.Method) login.Method {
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
