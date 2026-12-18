package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	authclassify "github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
)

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
	return loginMethod{method: method, form: form}, nil
}

type loginMethod struct {
	method authplugin.Method
	form   authplugin.Form
}

func (m loginMethod) Form() login.Form {
	switch m.form {
	case authplugin.FormCredential:
		return login.FormCredential
	case authplugin.FormRedirect:
		return login.FormRedirect
	case authplugin.FormRequest:
		return login.FormRequest
	}
	return ""
}

// Authenticate calls the credential method and classifies its error.
func (m loginMethod) Authenticate(ctx context.Context, username, password string) (login.Verdict, error) {
	cm, ok := m.method.(authplugin.CredentialMethod)
	if !ok {
		return login.Verdict{}, errors.New("the method is not a credential method")
	}
	assertion, err := cm.Authenticate(ctx, authplugin.Credential{Username: username, Password: password})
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
		}
		return login.Verdict{Failure: failure}, nil
	case authclassify.ClassUnavailable:
		return login.Verdict{Failure: &login.Failure{Class: login.FailureUnavailable, Err: err}}, nil
	case authclassify.ClassInputRequired, authclassify.ClassRevoked, authclassify.ClassUndecided, authclassify.ClassOther:
		return login.Verdict{}, fmt.Errorf("the credential method failed (%s): %w", class, err)
	}
	return login.Verdict{}, err
}

// passwordIssuer is the issuer of the Assertion of the built-in password method. The subject is
// the id of the user.
const passwordIssuer = "password"

// passwordUsers is what the built-in password method reads.
type passwordUsers interface {
	// UserByName reads the user whose email or username is name.
	UserByName(ctx context.Context, name string) (login.Facts, bool, error)
}

// passwordSettings is the `settings` of the built-in password instance.
type passwordSettings struct {
	UsernameLabel string `json:"username_label,omitempty" description:"label of the name input"`
	PasswordLabel string `json:"password_label,omitempty" description:"label of the password input"`
}

// passwordProvider is the kind password: the credential method that checks the password of a
// user of the database. It is the only built-in kind of core, and it cannot be disabled as a kind:
// the instance `password` can, and then only a superadmin logs in with it.
type passwordProvider struct {
	users passwordUsers
}

// Descriptor declares the kind password.
func (*passwordProvider) Descriptor() authplugin.Descriptor {
	settings, err := entityext.NewShape[passwordSettings](nil)
	if err != nil {
		// The shape is a fixed struct: a failure here is a programming error.
		panic(fmt.Errorf("password settings shape: %w", err))
	}
	return authplugin.Descriptor{
		Name:        entityext.Name(authprovider.BuiltinPasswordKind),
		Settings:    settings,
		Disableable: entityext.CannotDisable,
	}
}

// Configure makes the method of the instance. It reads nothing from the Env.
func (p *passwordProvider) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	if _, err := entityext.DecodeSettings[passwordSettings](cfg.Settings); err != nil {
		return nil, err
	}
	return &passwordMethod{users: p.users}, nil
}

type passwordMethod struct {
	users passwordUsers
}

// Check has nothing to connect to.
func (*passwordMethod) Check(context.Context) error { return nil }

// Authenticate verifies the password of the user the name entered names. A name that is no user
// and a user with no password take the work of a wrong password and answer the same error.
func (m *passwordMethod) Authenticate(ctx context.Context, c authplugin.Credential) (authplugin.Assertion, error) {
	f, found, err := m.users.UserByName(ctx, c.Username)
	if err != nil {
		return authplugin.Assertion{}, fmt.Errorf("read the user of the password login: %w", err)
	}
	if !found || f.PasswordHash == nil {
		login.SpendPasswordCheck(c.Password)
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	if !login.VerifyPassword(*f.PasswordHash, c.Password) {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	if !f.Active {
		return authplugin.Assertion{}, &authplugin.Rejected{Reason: login.ReasonUserInactive}
	}
	return authplugin.Assertion{Issuer: passwordIssuer, Subject: f.ID.String()}, nil
}

// Continue has no extra input to take.
func (*passwordMethod) Continue(context.Context, authplugin.Continuation) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
}
