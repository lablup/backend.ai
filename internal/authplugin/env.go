package authplugin

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"
)

// Clock is the time source of a plugin.
type Clock interface {
	Now() time.Time
}

// Dialer opens the TCP and TLS connections of a plugin (LDAP, a customer server).
type Dialer interface {
	// DialContext opens a TCP connection.
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
	// DialTLSContext opens a TLS connection with cfg. A nil cfg is the default configuration.
	DialTLSContext(ctx context.Context, network, address string, cfg *tls.Config) (net.Conn, error)
}

// Env is everything a plugin reaches outside itself. Core builds it once and gives it to
// Provider.Configure; a plugin keeps no other connection, source of randomness, clock or logger.
type Env struct {
	// HTTPClient makes the HTTP calls to the IdP.
	HTTPClient *http.Client
	// Dialer opens the TCP and TLS connections.
	Dialer Dialer
	// Rand is the source of random bytes (state, nonce, code verifier).
	Rand io.Reader
	// Clock tells the time (the expiry of a token, the age of a claim).
	Clock Clock
	// Logger is the log of the plugin. A value of a credential or a token is never logged.
	Logger *slog.Logger
}

// Validate checks that every member is set.
func (e Env) Validate() error {
	switch {
	case e.HTTPClient == nil:
		return errors.New("auth plugin env: HTTPClient is required")
	case e.Dialer == nil:
		return errors.New("auth plugin env: Dialer is required")
	case e.Rand == nil:
		return errors.New("auth plugin env: Rand is required")
	case e.Clock == nil:
		return errors.New("auth plugin env: Clock is required")
	case e.Logger == nil:
		return errors.New("auth plugin env: Logger is required")
	}
	return nil
}
