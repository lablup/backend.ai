package app

import (
	"context"
	"fmt"
	"net/url"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// redirectMethod is the login method of a plugin that is a redirect method. The optional
// contracts the plugin has are added by the types below, so the login finds only those the plugin
// implements.
type redirectMethod struct {
	loginMethod
	redirect authplugin.RedirectMethod
}

// Begin asks the plugin for the redirect to the IdP.
func (m redirectMethod) Begin(ctx context.Context, state, callbackURL string) (login.BeginVerdict, error) {
	r, err := m.redirect.Begin(ctx, authplugin.BeginRequest{State: state, CallbackURL: callbackURL})
	if err != nil {
		failure, err := failureOf(err)
		return login.BeginVerdict{Failure: failure}, err
	}
	if err := r.Validate(); err != nil {
		return login.BeginVerdict{}, fmt.Errorf("the redirect of the plugin: %w", err)
	}
	out := login.Redirect{URL: r.URL, Carry: r.Carry}
	if r.PostForm != nil {
		out.PostForm = &login.PostForm{Action: r.PostForm.Action, Fields: r.PostForm.Fields}
	}
	return login.BeginVerdict{Redirect: out}, nil
}

// Callback verifies the callback with the plugin and tells its failures as values.
func (m redirectMethod) Callback(ctx context.Context, req login.CallbackRequest) (login.CallbackVerdict, error) {
	a, err := m.redirect.HandleCallback(ctx, authplugin.CallbackRequest{
		Method: req.Method, Query: req.Query, Form: req.Form, CallbackURL: req.CallbackURL, Carry: req.Carry,
	})
	if err != nil {
		failure, err := failureOf(err)
		return login.CallbackVerdict{Failure: failure}, err
	}
	if err := a.Validate(); err != nil {
		return login.CallbackVerdict{}, fmt.Errorf("the assertion of the plugin: %w", err)
	}
	return login.CallbackVerdict{
		Identity: *externalOf(a),
		Session:  login.ExternalSession{SessionRef: a.ExternalSessionRef, IDToken: a.IDToken},
	}, nil
}

// logouter adds the logout address of the IdP.
type logouter struct{ plugin authplugin.Logouter }

// LogoutURL asks the plugin for the address that ends the session at the IdP.
func (l logouter) LogoutURL(ctx context.Context, req login.LogoutRequest) (string, error) {
	return l.plugin.LogoutURL(ctx, authplugin.LogoutRequest{
		Session:       authplugin.Session{Issuer: req.Issuer, Subject: req.Subject, ExternalSessionRef: req.SessionRef, IDToken: req.IDToken},
		PostLogoutURL: req.PostLogoutURL,
	})
}

// backchannel adds the back-channel logout of the IdP.
type backchannel struct {
	plugin authplugin.BackchannelLogouter
}

// VerifyBackchannelLogout verifies the logout call with the plugin and tells its failures as values.
func (b backchannel) VerifyBackchannelLogout(ctx context.Context, form url.Values) (login.BackchannelVerdict, error) {
	got, err := b.plugin.VerifyBackchannelLogout(ctx, authplugin.BackchannelRequest{Form: form})
	if err != nil {
		failure, err := failureOf(err)
		return login.BackchannelVerdict{Failure: failure}, err
	}
	return login.BackchannelVerdict{Logout: login.BackchannelLogout{Issuer: got.Issuer, Subject: got.Subject, SessionRef: got.ExternalSessionRef}, Forget: got.Forget}, nil
}

type redirectLogout struct {
	redirectMethod
	logouter
}

type redirectBackchannel struct {
	redirectMethod
	backchannel
}

type redirectBoth struct {
	redirectMethod
	logouter
	backchannel
}
