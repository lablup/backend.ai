package app

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// The limits of the calls a login method plugin makes in a recheck: the whole HTTP exchange and
// the opening of a connection.
const (
	authHTTPTimeout = 30 * time.Second
	authDialTimeout = 10 * time.Second
)

// newAuthPluginEnv builds what the login method plugins reach outside themselves.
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
