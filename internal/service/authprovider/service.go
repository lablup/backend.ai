package authproviderservice

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Method is a configured instance as the service reads it. The app wraps the Method of a plugin.
type Method interface {
	// Check tests the configuration against the outside and writes nothing.
	Check(ctx context.Context) error
	// IsRedirect reports whether the browser reaches the method by a redirect.
	IsRedirect() bool
	// HasBackchannelLogout reports whether the IdP calls the back-channel logout of the method.
	HasBackchannelLogout() bool
}

// Configurer makes the Method of an instance from the plugin of its kind. Configure returns an
// error for a configuration the plugin refuses.
type Configurer interface {
	// Registered reports whether the kind is registered.
	Registered(kind string) bool
	Configure(kind, slug string, settings entityext.Settings, secret json.RawMessage) (Method, error)
}

// Targets is what the service asks the database. The store of the login method implements it.
type Targets interface {
	// TestTarget decides the connection test of the instance (the UPDATE of the instance),
	// records it in the audit log and returns the kind, the settings and the decrypted secret.
	TestTarget(ctx context.Context, id entity.AuthProviderID) (authprovider.TestTarget, error)
}

// DefaultCheckTimeout is the longest a connection test takes when Options leaves it out.
const DefaultCheckTimeout = 30 * time.Second

// Options tune the services.
type Options struct {
	// CheckTimeout is the longest the Check of a plugin takes. Zero takes the default.
	CheckTimeout time.Duration
	// CallbackBase is the address the paths of the auth API hang under: the public address of
	// the API server with the path prefix of the API, such as https://api.example.com/api. Empty
	// gives no address.
	CallbackBase string
	// Logger records why an instance has no address. Nil is slog.Default.
	Logger *slog.Logger
}

// Tester runs the connection test of an instance. Build it with NewTester.
type Tester struct {
	targets    Targets
	configurer Configurer
	timeout    time.Duration
}

// NewTester returns the Tester.
func NewTester(targets Targets, configurer Configurer, opts Options) (*Tester, error) {
	switch {
	case targets == nil:
		return nil, errors.New("auth provider service: targets is required")
	case configurer == nil:
		return nil, errors.New("auth provider service: configurer is required")
	case opts.CheckTimeout < 0:
		return nil, errors.New("auth provider service: CheckTimeout must not be negative")
	}
	t := &Tester{targets: targets, configurer: configurer, timeout: opts.CheckTimeout}
	if t.timeout == 0 {
		t.timeout = DefaultCheckTimeout
	}
	return t, nil
}

// TestAuthProvider runs the Check of the plugin of the instance. A kind that is not registered
// or a stored configuration the plugin rejects is a conflict with the stored state, and a Check that fails is bad
// gateway: the cause is not in the error shown to the caller.
func (t *Tester) TestAuthProvider(ctx context.Context, id entity.AuthProviderID) error {
	target, err := t.targets.TestTarget(ctx, id)
	if err != nil {
		return err
	}
	if !t.configurer.Registered(target.Kind) {
		return errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.Conflict).
			WithMsg("the login method kind " + target.Kind + " is not registered")
	}
	m, err := t.configurer.Configure(target.Kind, target.Slug, target.Settings, target.Secret)
	if err != nil {
		return errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.Conflict).
			WithMsg("the login method kind " + target.Kind + " does not accept the stored configuration of the instance")
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	if err := m.Check(ctx); err != nil {
		return errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.BadGateway).
			Wrap(fmt.Errorf("connection test of %s (%s): %w", target.Slug, target.Kind, err))
	}
	return nil
}

// Addresser makes the addresses of an instance. Build it with NewAddresser.
type Addresser struct {
	configurer Configurer
	base       string
	log        *slog.Logger
}

// NewAddresser returns the Addresser.
func NewAddresser(configurer Configurer, opts Options) (*Addresser, error) {
	if configurer == nil {
		return nil, errors.New("auth provider service: configurer is required")
	}
	a := &Addresser{configurer: configurer, base: opts.CallbackBase, log: opts.Logger}
	if a.log == nil {
		a.log = slog.Default()
	}
	return a, nil
}

// Addresses reads the form of the plugin of the kind and gives it to authprovider.AddressesOf.
// An instance with no public address, of a kind that is not registered or that its plugin does
// not accept has none. It configures the plugin on each call, once for each row a read
// returns, and caches nothing.
func (a *Addresser) Addresses(kind, slug string, settings entityext.Settings, secret json.RawMessage) authprovider.Addresses {
	if a.base == "" {
		return authprovider.Addresses{}
	}
	m, err := a.configurer.Configure(kind, slug, settings, secret)
	if err != nil {
		a.log.Debug("no address for the login method instance", "slug", slug, "kind", kind, "error", err.Error())
		return authprovider.Addresses{}
	}
	return authprovider.AddressesOf(a.base, slug, m.IsRedirect(), m.HasBackchannelLogout())
}
