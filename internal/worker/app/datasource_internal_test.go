package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"syscall"
	"testing"
)

type warnings struct{ n *int }

func (warnings) Enabled(context.Context, slog.Level) bool { return true }

func (w warnings) Handle(_ context.Context, r slog.Record) error {
	if r.Level == slog.LevelWarn {
		*w.n++
	}
	return nil
}

func (w warnings) WithAttrs([]slog.Attr) slog.Handler { return w }

func (w warnings) WithGroup(string) slog.Handler { return w }

//nolint:paralleltest // replaces the default logger to count its warnings
func TestAFailureThatDiffersByThePortWarnsOnce(t *testing.T) {
	n := 0
	previous := slog.Default()
	slog.SetDefault(slog.New(warnings{n: &n}))
	t.Cleanup(func() { slog.SetDefault(previous) })
	dial := func(port int, cause error) error {
		return fmt.Errorf("check the data source: %w", &net.OpError{
			Op: "dial", Net: "tcp", Source: &net.TCPAddr{Port: port}, Addr: &net.TCPAddr{Port: 5432}, Err: cause,
		})
	}
	var d dataSources
	var last attempt
	for _, port := range []int{40001, 40002} {
		last = d.report(t.Context(), last, ensureFailed, dial(port, syscall.ECONNREFUSED))
	}
	if n != 1 {
		t.Fatalf("%d warnings of two errors that differ by the port, want one", n)
	}
	d.report(t.Context(), last, ensureFailed, dial(40003, errors.New("the connection was reset")))
	if n != 2 || strings.Contains(last.cause, "40001") {
		t.Fatalf("%d warnings, cause %q, want a second warning and no address", n, last.cause)
	}
}

//nolint:paralleltest // replaces the default logger to count its warnings
func TestADNSFailureThatDiffersByThePortWarnsOnce(t *testing.T) {
	n := 0
	previous := slog.Default()
	slog.SetDefault(slog.New(warnings{n: &n}))
	t.Cleanup(func() { slog.SetDefault(previous) })
	lookup := func(port int) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{
			Name: "prometheus", IsTimeout: true,
			Err: fmt.Sprintf("read udp 127.0.0.1:%d->127.0.0.1:53: i/o timeout", port),
		}}
	}
	var d dataSources
	var last attempt
	for _, port := range []int{40001, 40002} {
		last = d.report(t.Context(), last, ensureFailed, lookup(port))
	}
	if n != 1 {
		t.Fatalf("%d warnings of two lookups that differ by the port, want one", n)
	}
	d.report(t.Context(), last, ensureFailed, &net.DNSError{Name: "prometheus", IsNotFound: true})
	if n != 2 {
		t.Fatalf("%d warnings, want a second one for another cause", n)
	}
}
