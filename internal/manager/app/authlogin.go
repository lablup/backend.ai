package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	authclassify "github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/password"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// loginForms maps the form of a plugin to that of the login. Open refuses any other form.
func loginForms(f authplugin.Form) (login.Form, bool) {
	switch f {
	case authplugin.FormCredential:
		return login.FormCredential, true
	case authplugin.FormRedirect:
		return login.FormRedirect, true
	case authplugin.FormRequest:
		return login.FormRequest, true
	}
	return "", false
}

// loginMethods is login.Methods over the registry of the login method kinds: it configures the
// plugin of an instance and tells its failures as the values login.Failure.
type loginMethods struct {
	registry *authplugin.Registry
	env      authplugin.Env
}

// Enabled reports whether the kind is registered and enabled.
func (m loginMethods) Enabled(kind string) bool {
	return m.registry.Enabled(entityext.Name(kind))
}

// Open configures the plugin of the instance.
func (m loginMethods) Open(inst login.Instance) (login.Method, error) {
	ext, ok := m.registry.Get(entityext.Name(inst.Kind))
	if !ok {
		return nil, fmt.Errorf("the kind %q of the instance %q is not registered", inst.Kind, inst.Slug)
	}
	method, err := ext.Spec.Provider.Configure(m.env, authplugin.Config{Slug: inst.Slug, Settings: inst.Settings})
	if err != nil {
		return nil, err
	}
	form, err := authplugin.FormOf(method)
	if err != nil {
		return nil, err
	}
	known, ok := loginForms(form)
	if !ok {
		return nil, fmt.Errorf("the method of the instance %q has the form %q, which the login does not know", inst.Slug, form)
	}
	return loginMethod{method: method, form: known}, nil
}

type loginMethod struct {
	method authplugin.Method
	form   login.Form
}

func (m loginMethod) Form() login.Form { return m.form }

// Authenticate calls the credential method and classifies its error.
func (m loginMethod) Authenticate(ctx context.Context, username, plain string) (login.Verdict, error) {
	cm, ok := m.method.(authplugin.CredentialMethod)
	if !ok {
		return login.Verdict{}, errors.New("the method is not a credential method")
	}
	assertion, err := cm.Authenticate(ctx, authplugin.Credential{Username: username, Password: plain})
	if err == nil {
		return login.Verdict{Subject: assertion.Subject}, nil
	}
	switch class := authclassify.Classify(err); class {
	case authclassify.ClassInvalidCredentials:
		return login.Verdict{Failure: &login.Failure{Class: login.FailureInvalidCredentials}}, nil
	case authclassify.ClassRejected:
		failure := &login.Failure{Class: login.FailureRejected}
		if rej, ok := authclassify.AsRejected(err); ok {
			failure.Reason = rej.Reason
			if rej.Reason == password.ReasonUserInactive {
				failure.Reason = login.ReasonUserInactive
			}
		}
		return login.Verdict{Failure: failure}, nil
	case authclassify.ClassUnavailable:
		return login.Verdict{Failure: &login.Failure{Class: login.FailureUnavailable, Err: err}}, nil
	case authclassify.ClassInputRequired, authclassify.ClassRevoked, authclassify.ClassUndecided, authclassify.ClassOther:
		return login.Verdict{}, fmt.Errorf("the credential method failed (%s): %w", class, err)
	}
	return login.Verdict{}, err
}
