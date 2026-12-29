package app

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
	"github.com/lablup/backend.ai/internal/authplugin/password"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/login"
	userstore "github.com/lablup/backend.ai/internal/store/api/user"
)

// passwordSettings is the `settings` of the built-in password instance.
type passwordSettings struct {
	UsernameLabel string `json:"username_label,omitempty" description:"label of the name input"`
	PasswordLabel string `json:"password_label,omitempty" description:"label of the password input"`
}

// loginUsers is what the password method reads of the users: the login store.
type loginUsers interface {
	// UserByName reads the user whose email or username is name.
	UserByName(ctx context.Context, name string) (login.Facts, bool, error)
}

// passwordProvider is the kind password. It cannot be disabled as a kind: the instance `password`
// can, and then only a superadmin logs in with it. The method is authplugin/password over the
// users of the login store and the password check of the domain.
type passwordProvider struct {
	users loginUsers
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
	return password.NewMethod(passwordUsers{users: p.users}, passwordChecker{}), nil
}

// passwordUsers gives the method the users of the login store as plain values.
type passwordUsers struct {
	users loginUsers
}

func (u passwordUsers) UserByName(ctx context.Context, name string) (password.User, bool, error) {
	f, found, err := u.users.UserByName(ctx, name)
	if err != nil || !found {
		return password.User{}, false, err
	}
	return password.User{ID: f.ID.String(), PasswordHash: f.PasswordHash, Active: f.MayLogin()}, true, nil
}

// passwordChecker checks a password with the hash of the domain.
type passwordChecker struct{}

func (passwordChecker) Verify(hash, plain string) bool {
	return login.VerifyPassword(hash, plain, userstore.Bcrypt{})
}
func (passwordChecker) Spend(plain string) { login.SpendPasswordCheck(plain) }
