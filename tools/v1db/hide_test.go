package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestHideServer(t *testing.T) {
	t.Parallel()
	// localhost has an IPv4 and an IPv6 address, so the error has a line for each attempt.
	const server = "postgres://made-user:made-up@localhost:1/made-db?sslmode=disable"
	conn, err := pgx.Connect(t.Context(), server)
	if err == nil {
		defer func() { _ = conn.Close(t.Context()) }()
		t.Fatal("connected to a port that nothing listens on")
	}
	lines := strings.Split(err.Error(), "\n")
	for name, text := range map[string]string{
		"the whole error": err.Error(),
		"its last line":   lines[len(lines)-1],
		"many lines":      "migrate: take over: failed to connect to `user=made-user database=made-db`:\n\t[::1]:1 (localhost): dial error: connection refused\n\t127.0.0.1:1 (localhost): dial error: connection refused",
	} {
		got := hideServer(text, server)
		for _, secret := range []string{"made", "localhost", "127.0.0.1", "::1"} {
			if strings.Contains(got, secret) {
				t.Errorf("%s: %q is left in %q", name, secret, got)
			}
		}
		if !strings.Contains(got, "connection refused") {
			t.Errorf("%s: the cause is gone from %q", name, got)
		}
	}
	for text, want := range map[string]string{
		`FATAL: password authentication failed for user "made" (SQLSTATE 28P01)`: `FATAL: password authentication failed for user "<hidden>" (SQLSTATE 28P01)`,
		"lookup made.invalid on 10.0.0.1:53: no such host":                       "lookup <host> on <address>: no such host",
		"timeout: context deadline exceeded":                                     "timeout: context deadline exceeded",
	} {
		if got := hideServer(text, ""); got != want {
			t.Errorf("hideServer(%q) = %q, want %q", text, got, want)
		}
	}
	hidden := hideError(ErrMismatch, server)
	if !errors.Is(hidden, ErrMismatch) || hideError(nil, server) != nil {
		t.Errorf("hideError = %v", hidden)
	}
}
