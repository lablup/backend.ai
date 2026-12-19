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

	authprovidersrest "github.com/lablup/backend.ai/internal/api/rest/authproviders"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/authplugin"
	authclassify "github.com/lablup/backend.ai/internal/authplugin/classify"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	authproviderservice "github.com/lablup/backend.ai/internal/service/authprovider"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	authproviderstore "github.com/lablup/backend.ai/internal/store/api/authprovider"
	"github.com/lablup/backend.ai/internal/store/common/graph"
)

// The limits of the calls a login method plugin makes: the whole HTTP exchange and the
// opening of a connection.
const (
	authHTTPTimeout = 30 * time.Second
	authDialTimeout = 10 * time.Second
)

// authProviderSlot is the slot of the login method instances (REST tag auth-providers): the
// store, the REST tag and the connection test. The tag is REST only.
type authProviderSlot struct {
	emptySlot
	store  *authproviderstore.Store
	tester *authproviderservice.Tester
}

func (s *authProviderSlot) build(d storeDeps) error {
	reg, err := authProviderRegistry(d.registries)
	if err != nil {
		return err
	}
	cfg := authConfigurer{registry: reg, env: newAuthPluginEnv()}
	addresser, err := authproviderservice.NewAddresser(cfg, authproviderservice.Options{CallbackBase: callbackBase(d.publicURL), Logger: slog.Default()})
	if err != nil {
		return err
	}
	st, err := authproviderstore.New(authproviderstore.Deps{
		Pools:     d.pools,
		Gate:      d.gate,
		Audit:     audit.New(),
		Graph:     graph.New(),
		Positions: d.positions,
		Kinds:     reg,
		Addresser: addresser,
		Secrets:   d.secrets,
		Switcher:  d.entityExt,
	})
	if err != nil {
		return err
	}
	s.store = st
	s.tester, err = authproviderservice.NewTester(st, cfg, authproviderservice.Options{})
	return err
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

// authConfigurer makes the Method of an instance from the registry of the kinds, as the login
// method service reads it.
type authConfigurer struct {
	registry *authplugin.Registry
	env      authplugin.Env
}

// Registered reports whether the kind is registered.
func (c authConfigurer) Registered(kind string) bool {
	_, ok := c.registry.Get(entityext.Name(kind))
	return ok
}

// Configure configures the plugin of the kind.
func (c authConfigurer) Configure(kind, slug string, settings entityext.Settings, secret json.RawMessage) (authproviderservice.Method, error) {
	ext, ok := c.registry.Get(entityext.Name(kind))
	if !ok {
		return nil, errors.New("the login method kind is not registered")
	}
	m, err := ext.Spec.Provider.Configure(c.env, authplugin.Config{Slug: slug, Settings: settings, Secret: secret})
	if err != nil {
		return nil, err
	}
	form, err := authplugin.FormOf(m)
	if err != nil {
		return nil, err
	}
	_, backchannel := m.(authplugin.BackchannelLogouter)
	return authMethod{Method: m, redirect: form == authplugin.FormRedirect, backchannel: backchannel}, nil
}

// authMethod is a Method of a plugin with its form and its optional contract read.
type authMethod struct {
	authplugin.Method
	redirect, backchannel bool
}

// Check runs the Check of the plugin. The error says which kind of failure it is.
func (m authMethod) Check(ctx context.Context) error {
	if err := m.Method.Check(ctx); err != nil {
		return fmt.Errorf("%s: %w", authclassify.Classify(err), err)
	}
	return nil
}

func (m authMethod) IsRedirect() bool           { return m.redirect }
func (m authMethod) HasBackchannelLogout() bool { return m.backchannel }

// callbackBase is the address the auth API paths hang under, empty without a public address.
func callbackBase(publicURL string) string {
	if publicURL == "" {
		return ""
	}
	return publicURL + apiPrefix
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
		HTTPClient: newAuthHTTPClient(),
		Dialer:     authDialer{},
		Rand:       rand.Reader,
		Clock:      systemClock{},
		Logger:     slog.Default(),
	}
}

// newAuthHTTPClient is the HTTP client of the plugins: its connections are opened by authDialer,
// and it follows no redirect, so a signed credential goes to the configured address only.
func newAuthHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = authDialer{}.DialContext
	return &http.Client{
		Timeout:       authHTTPTimeout,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// authDialer opens the TCP and TLS connections of a plugin.
type authDialer struct{}

func (authDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: authDialTimeout}
	return d.DialContext(ctx, network, address)
}

func (authDialer) DialTLSContext(ctx context.Context, network, address string, cfg *tls.Config) (net.Conn, error) {
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: authDialTimeout}, Config: cfg}
	return d.DialContext(ctx, network, address)
}
