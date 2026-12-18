package app

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/lablup/backend.ai/internal/api/authproviderapi"
	authprovidersrest "github.com/lablup/backend.ai/internal/api/rest/authproviders"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/authplugin"
	authclassify "github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	authproviderstore "github.com/lablup/backend.ai/internal/store/api/authprovider"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// authCheckTimeout is the longest the connection test of an instance takes.
const authCheckTimeout = 30 * time.Second

// authProviderSlot is the slot of the login method instances (REST tag auth-providers): the
// store, the REST tag and the connection test. The tag is REST only.
type authProviderSlot struct {
	emptySlot
	store  *authproviderstore.Store
	tester *authProviderTester
}

func (s *authProviderSlot) build(d storeDeps) error {
	reg, err := authProviderRegistry(d.registries)
	if err != nil {
		return err
	}
	env := newAuthPluginEnv()
	st, err := authproviderstore.New(authproviderstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
		Kinds:     reg,
		Addresser: authAddresses{publicURL: d.publicURL, registry: reg, env: env},
		Secrets:   d.secrets,
		Switcher:  d.entityExt,
	})
	if err != nil {
		return err
	}
	s.store = st
	s.tester = &authProviderTester{targets: st, registry: reg, env: env, timeout: authCheckTimeout}
	return nil
}

func (s *authProviderSlot) mount(mux *http.ServeMux, baseURL string, v *validate.Validator) {
	authprovidersrest.Mount(mux, baseURL, authprovidersrest.Deps{Ops: s.store, Tester: s.tester}, v)
}

// authProviderRegistry returns the registry of the login method kinds from the list the slots
// read in storeDeps.registries.
func authProviderRegistry(list []entityext.Switchable) (*authplugin.Registry, error) {
	for _, s := range list {
		if reg, ok := s.(*authplugin.Registry); ok {
			return reg, nil
		}
	}
	return nil, errors.New("the login method registry is not registered")
}

// authAddresses makes the addresses of an instance that are registered at the IdP, from the
// public address of the server and the form of the plugin of the kind.
type authAddresses struct {
	publicURL string
	registry  *authplugin.Registry
	env       authplugin.Env
}

// Addresses returns the callback of a redirect method and, when the method receives it, the
// back-channel logout. An instance of a kind that is not registered, one that its plugin does
// not configure and a server with no public address have none.
func (a authAddresses) Addresses(kind, slug string, settings entityext.Settings, secret json.RawMessage) authprovider.Addresses {
	if a.publicURL == "" {
		return authprovider.Addresses{}
	}
	ext, ok := a.registry.Get(entityext.Name(kind))
	if !ok {
		return authprovider.Addresses{}
	}
	m, err := ext.Spec.Provider.Configure(a.env, authplugin.Config{Slug: slug, Settings: settings, Secret: secret})
	if err != nil {
		return authprovider.Addresses{}
	}
	if form, err := authplugin.FormOf(m); err != nil || form != authplugin.FormRedirect {
		return authprovider.Addresses{}
	}
	base := a.publicURL + apiPrefix + "/v2/auth/redirect/" + url.PathEscape(slug)
	out := authprovider.Addresses{Callback: base + "/callback"}
	if _, ok := m.(authplugin.BackchannelLogouter); ok {
		out.BackchannelLogout = base + "/backchannel-logout"
	}
	return out
}

// authTargets is the part of the store the connection test reads.
type authTargets interface {
	TestTarget(ctx context.Context, id entity.AuthProviderID) (authprovider.TestTarget, error)
}

// authProviderTester runs the connection test of an instance: the store decides it (the audit
// entry is written in that transaction), then the plugin of the kind connects after the
// transaction ends.
type authProviderTester struct {
	targets  authTargets
	registry *authplugin.Registry
	env      authplugin.Env
	timeout  time.Duration
}

// TestAuthProvider configures the plugin of the kind of the instance and calls its Check. A
// kind that is not registered or a configuration the plugin refuses is invalid input. A Check
// that fails is bad gateway: the cause is logged and not shown.
func (t *authProviderTester) TestAuthProvider(ctx context.Context, id entity.AuthProviderID) error {
	target, err := t.targets.TestTarget(ctx, id)
	if err != nil {
		return err
	}
	ext, ok := t.registry.Get(entityext.Name(target.Kind))
	if !ok {
		return authproviderapi.InvalidInput(errcode.Update, "the login method kind "+target.Kind+" is not registered")
	}
	m, err := ext.Spec.Provider.Configure(t.env, authplugin.Config{Slug: target.Slug, Settings: target.Settings, Secret: target.Secret})
	if err != nil {
		return authproviderapi.InvalidInput(errcode.Update, "the login method kind "+target.Kind+" does not accept the configuration of the instance")
	}
	ctx, cancel := context.WithTimeout(ctx, t.timeout)
	defer cancel()
	if err := m.Check(ctx); err != nil {
		return errcode.NewEntity(authprovider.Type(), errcode.Update, errcode.BadGateway).
			Wrap(fmt.Errorf("connection test of %s (%s): %s: %w", target.Slug, target.Kind, authclassify.Classify(err), err))
	}
	return nil
}

// checkPublicURL checks the public address of the server: an http or https address with a host
// and no user, path, query or fragment. A trailing slash is dropped.
func checkPublicURL(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", fmt.Errorf("public url %q: want an http or https address with a host and no path", raw)
	}
	return u.Scheme + "://" + u.Host, nil
}

// newAuthPluginEnv builds what the login method plugins reach outside themselves: the network
// with the connection timeouts, the system random source and clock, and the server log.
func newAuthPluginEnv() authplugin.Env {
	return authplugin.Env{
		HTTPClient: &http.Client{Timeout: authCheckTimeout},
		Dialer:     authDialer{},
		Rand:       rand.Reader,
		Clock:      systemClock{},
		Logger:     slog.Default(),
	}
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// authDialer opens the TCP and TLS connections of a plugin.
type authDialer struct{}

func (authDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func (authDialer) DialTLSContext(ctx context.Context, network, address string, cfg *tls.Config) (net.Conn, error) {
	d := tls.Dialer{Config: cfg}
	return d.DialContext(ctx, network, address)
}
