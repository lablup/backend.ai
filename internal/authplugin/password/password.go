// Package password is the kind password of the login methods (BEP-1101): the credential method
// that checks the password of a user of the database. It is the only built-in kind of core, and it
// cannot be disabled as a kind: the instance `password` can, and then only a superadmin logs in
// with it. The users are read through the Users interface the assembly passes in, so the package
// imports no store (depguard rule `authplugin-password`).
package password

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
)

// Issuer is the issuer of the Assertion of the built-in password method. The subject is
// the id of the user.
const Issuer = "password"

// Users is what the built-in password method reads.
type Users interface {
	// UserByName reads the user whose email or username is name.
	UserByName(ctx context.Context, name string) (login.Facts, bool, error)
}

// Settings is the `settings` of the built-in password instance.
type Settings struct {
	UsernameLabel string `json:"username_label,omitempty" description:"label of the name input"`
	PasswordLabel string `json:"password_label,omitempty" description:"label of the password input"`
}

// Provider is the kind password: the credential method that checks the password of a
// user of the database. It is the only built-in kind of core, and it cannot be disabled as a kind:
// the instance `password` can, and then only a superadmin logs in with it.
type Provider struct {
	users Users
}

// New returns the provider over users, which the assembly gives it: the plugin imports no store.
func New(users Users) *Provider {
	return &Provider{users: users}
}

// Descriptor declares the kind password.
func (*Provider) Descriptor() authplugin.Descriptor {
	settings, err := entityext.NewShape[Settings](nil)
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
func (p *Provider) Configure(env authplugin.Env, cfg authplugin.Config) (authplugin.Method, error) {
	if err := env.Validate(); err != nil {
		return nil, err
	}
	if _, err := entityext.DecodeSettings[Settings](cfg.Settings); err != nil {
		return nil, err
	}
	return &method{users: p.users}, nil
}

type method struct {
	users Users
}

// Check has nothing to connect to.
func (*method) Check(context.Context) error { return nil }

// Authenticate verifies the password of the user the name entered names. A name that is no user
// and a user with no password take the work of a wrong password and answer the same error.
func (m *method) Authenticate(ctx context.Context, c authplugin.Credential) (authplugin.Assertion, error) {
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
	return authplugin.Assertion{Issuer: Issuer, Subject: f.ID.String()}, nil
}

// Continue has no extra input to take.
func (*method) Continue(context.Context, authplugin.Continuation) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
}
