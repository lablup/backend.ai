// Package authplugintest is the contract test kit of the login method plugins (BEP-1101). A
// plugin registers its Provider and runs RunCredential, RunRedirect or RunRequest with the values
// of a working instance; the kit checks the rules of the contract that every plugin shares.
// FakeCredential and FakeRedirect are plugins of the contract with no outside, for the tests of
// core and for the kit itself.
package authplugintest

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// epoch is the time of the FixedClock of NewEnv.
func epoch() time.Time { return time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) }

// FixedClock is a Clock that tells the same time until Set changes it.
type FixedClock struct {
	mu  sync.Mutex
	now time.Time
}

// Now returns the time.
func (c *FixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Set changes the time.
func (c *FixedClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// noNetwork refuses every connection: a plugin under test reaches no outside unless the test
// gives it a client or a dialer.
type noNetwork struct{}

func (noNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("authplugintest: network access refused")
}

func (noNetwork) DialContext(context.Context, string, string) (net.Conn, error) {
	return nil, errors.New("authplugintest: network access refused")
}

func (noNetwork) DialTLSContext(context.Context, string, string, *tls.Config) (net.Conn, error) {
	return nil, errors.New("authplugintest: network access refused")
}

// Log is the log of a plugin under test. Text is everything the plugin logged.
type Log struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

// Write appends to the log.
func (l *Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

// Text returns what was logged.
func (l *Log) Text() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// Env is an Env for a test: no network, a fixed clock at 2027-01-01 UTC, a random source of a fixed seed
// and a Logger that writes to Log.
type Env struct {
	authplugin.Env
	Clock *FixedClock
	Log   *Log
}

// NewEnv returns the Env of a test. The HTTP client and the dialer refuse every connection; set
// them after the call to let the plugin reach a test server.
func NewEnv() Env {
	clock := &FixedClock{now: epoch()}
	log := &Log{}
	var seed [32]byte
	return Env{
		Env: authplugin.Env{
			HTTPClient: &http.Client{Transport: noNetwork{}},
			Dialer:     noNetwork{},
			Rand:       randReader{rand.NewChaCha8(seed)},
			Clock:      clock,
			Logger:     slog.New(slog.NewTextHandler(log, &slog.HandlerOptions{Level: slog.LevelDebug})),
		},
		Clock: clock,
		Log:   log,
	}
}

type randReader struct{ r *rand.ChaCha8 }

func (r randReader) Read(p []byte) (int, error) { return r.r.Read(p) }

// Register returns a Registry with providers registered, and fails the test when one is refused.
func Register(t testing.TB, providers ...authplugin.Provider) *authplugin.Registry {
	t.Helper()
	r := authplugin.NewRegistry()
	for _, p := range providers {
		if err := authplugin.Register(r, p); err != nil {
			t.Fatalf("register %s: %v", p.Descriptor().Name, err)
		}
	}
	return r
}
