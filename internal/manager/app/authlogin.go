package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	authclassify "github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/authplugin/password"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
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
	method, err := ext.Spec.Provider.Configure(m.env, authplugin.Config{Slug: inst.Slug, Settings: inst.Settings, Secret: inst.Secret})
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
	return loginMethod{method: method, form: known, builtin: inst.Kind == authprovider.BuiltinPasswordKind}, nil
}

type loginMethod struct {
	method authplugin.Method
	form   login.Form
	// builtin is true for the kind password: its subject is the id of the user. The subject of any
	// other kind is the account at the IdP.
	builtin bool
}

func (m loginMethod) Form() login.Form { return m.form }

// Authenticate calls the credential method and classifies its error.
func (m loginMethod) Authenticate(ctx context.Context, username, plain string) (login.Verdict, error) {
	cm, ok := m.method.(authplugin.CredentialMethod)
	if !ok {
		return login.Verdict{}, errors.New("the method is not a credential method")
	}
	assertion, err := cm.Authenticate(ctx, authplugin.Credential{Username: username, Password: plain})
	return m.verdict(assertion, err)
}

// Continue calls the credential method with the input it asked for.
func (m loginMethod) Continue(ctx context.Context, carry []byte, inputs map[string]string) (login.Verdict, error) {
	cm, ok := m.method.(authplugin.CredentialMethod)
	if !ok {
		return login.Verdict{}, errors.New("the method is not a credential method")
	}
	assertion, err := cm.Continue(ctx, authplugin.Continuation{Carry: carry, Inputs: inputs})
	return m.verdict(assertion, err)
}

// verdict turns the result of a credential method into the verdict of the login.
func (m loginMethod) verdict(assertion authplugin.Assertion, err error) (login.Verdict, error) {
	if err == nil {
		if m.builtin {
			return login.Verdict{Subject: assertion.Subject}, nil
		}
		if err := assertion.Validate(); err != nil {
			return login.Verdict{}, err
		}
		return login.Verdict{External: externalOf(assertion)}, nil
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
	case authclassify.ClassInputRequired:
		need, _ := authclassify.AsInputRequired(err)
		return login.Verdict{Input: inputRequestOf(need)}, nil
	case authclassify.ClassRevoked, authclassify.ClassUndecided, authclassify.ClassOther:
		return login.Verdict{}, fmt.Errorf("the credential method failed (%s): %w", class, err)
	}
	return login.Verdict{}, err
}

func externalOf(a authplugin.Assertion) *login.External {
	return &login.External{
		Issuer: a.Issuer, Subject: a.Subject, Claims: a.Claims, RefreshToken: a.RefreshToken, ACR: a.ACR,
		Profile: login.ExternalProfile{Username: a.Profile.Username, Email: a.Profile.Email, EmailVerified: a.Profile.EmailVerified, FullName: a.Profile.FullName},
	}
}

func inputRequestOf(need *authplugin.InputRequired) *login.InputRequest {
	out := &login.InputRequest{Prompt: need.Prompt, Carry: need.Carry, Fields: make([]login.InputField, len(need.Fields))}
	for i, f := range need.Fields {
		out.Fields[i] = login.InputField{Name: f.Name, Label: f.Label, Secret: f.Secret}
	}
	return out
}

// identityResolver is loginservice.Identities over the user identity store: it tells the
// rejections of the instance as values.
type identityResolver struct {
	store useridentity.Resolver
}

// Resolve links the identity to a user.
func (r identityResolver) Resolve(ctx context.Context, provider entity.AuthProviderID, ext login.External) (login.Resolved, error) {
	res, err := r.store.Resolve(ctx, useridentity.ResolveInput{Provider: provider, Identity: identityOf(ext)})
	if err == nil {
		if res.Kind == useridentity.KindLinkRequired {
			return login.Resolved{Kind: login.ResolvedLinkRequired}, nil
		}
		return login.Resolved{Kind: login.ResolvedUser, UserID: res.UserID}, nil
	}
	var userErr *useridentity.UserError
	switch {
	case errors.Is(err, useridentity.ErrDenied), errors.Is(err, useridentity.ErrConflict), errors.Is(err, useridentity.ErrInvalidIdentity):
		// An identity that names no account is a failed login, counted as one.
		return login.Resolved{Kind: login.ResolvedDenied}, nil
	case errors.As(err, &userErr) && errors.Is(err, useridentity.ErrApprovalPending):
		return login.Resolved{Kind: login.ResolvedApprovalPending, UserID: userErr.UserID}, nil
	case errors.As(err, &userErr) && errors.Is(err, useridentity.ErrInactive):
		return login.Resolved{Kind: login.ResolvedInactive, UserID: userErr.UserID}, nil
	}
	return login.Resolved{}, err
}

func identityOf(ext login.External) useridentity.Identity {
	return useridentity.Identity{
		Issuer: ext.Issuer, Subject: ext.Subject, Claims: ext.Claims, RefreshToken: ext.RefreshToken,
		Profile: useridentity.Profile{Username: ext.Profile.Username, Email: ext.Profile.Email, EmailVerified: ext.Profile.EmailVerified, FullName: ext.Profile.FullName},
	}
}
