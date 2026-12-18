package authplugin

import (
	"context"
	"errors"
	"net/url"
)

// BeginRequest is the input of Begin.
type BeginRequest struct {
	// State is the value core made for this login. The plugin sends it to the IdP and it comes
	// back in the callback.
	State string
	// CallbackURL is the address of the callback of the instance, registered at the IdP.
	CallbackURL string
}

// PostForm is a form the browser submits to the IdP by POST.
type PostForm struct {
	Action string
	Fields map[string]string
}

// Redirect is where Begin sends the browser: an address to navigate to, or a form to submit.
type Redirect struct {
	// URL is the address to navigate to. Empty when PostForm is set.
	URL string
	// PostForm is the form to submit. Nil when URL is set.
	PostForm *PostForm
	// Carry is what HandleCallback needs (the nonce, the code verifier). Core keeps it encrypted
	// with the login challenge and gives it back in CallbackRequest.
	Carry []byte
}

// Validate checks that the redirect is one of an address and a form.
func (r Redirect) Validate() error {
	switch {
	case r.URL != "" && r.PostForm != nil:
		return errors.New("redirect: URL and PostForm are both set")
	case r.URL == "" && r.PostForm == nil:
		return errors.New("redirect: neither URL nor PostForm is set")
	case r.PostForm != nil && r.PostForm.Action == "":
		return errors.New("redirect: PostForm.Action is required")
	}
	return nil
}

// CallbackRequest is the callback of the IdP. The browser makes it by GET (Query) or by POST
// (Form). Query and Form hold every parameter the request carried, the ones the API schema
// declares (`code`, `state`) and the others (`iss`, `session_state`, `SAMLart`): the REST
// handler passes the raw `URL.Query()` and the raw `PostForm`.
type CallbackRequest struct {
	// Method is the HTTP method of the callback, GET or POST.
	Method string
	Query  url.Values
	Form   url.Values
	// CallbackURL is the address the callback came to, the one Begin was given.
	CallbackURL string
	// Carry is the Carry of the Redirect Begin returned.
	Carry []byte
}

// RedirectMethod sends the browser to the IdP and receives the callback. Core checks the state
// and the login-start cookie before HandleCallback, so a plugin does not.
type RedirectMethod interface {
	Method
	// Begin makes the redirect to the IdP.
	Begin(ctx context.Context, req BeginRequest) (Redirect, error)
	// HandleCallback verifies the callback of the IdP. It returns ErrInvalidCredentials for a
	// callback that does not verify, *Rejected for an error the IdP reports (`access_denied`),
	// or ErrUnavailable.
	HandleCallback(ctx context.Context, req CallbackRequest) (Assertion, error)
}
