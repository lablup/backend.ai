package db_test

import (
	"context"
	"testing"
	"time"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

func TestOptionsComplete(t *testing.T) {
	tests := []struct {
		name    string
		opts    db.Options
		wantErr bool
	}{
		{name: "url only", opts: db.Options{URL: "postgres://u:p@localhost:5432/db"}},
		{name: "all fields", opts: db.Options{
			URL:       "postgres://u:p@localhost:5432/db",
			MaxConns:  4,
			ListenURL: "postgres://u:p@localhost:5433/db",
		}},
		{name: "missing url", opts: db.Options{}, wantErr: true},
		{name: "negative max conns", opts: db.Options{URL: "postgres://u@localhost/db", MaxConns: -1}, wantErr: true},
		{name: "invalid url", opts: db.Options{URL: "postgres://u@localhost:notaport/db"}, wantErr: true},
		{name: "invalid listen url", opts: db.Options{URL: "postgres://u@localhost/db", ListenURL: "postgres://u@localhost:notaport/db"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.opts.Complete()
			if (err != nil) != tt.wantErr {
				t.Fatalf("Complete() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestOpenDefaultsAndLazyConnect(t *testing.T) {
	cfg, err := db.Options{URL: "postgres://u:p@127.0.0.1:1/db"}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Open() must not connect: %v", err)
	}
	defer pool.Close()
	if got, want := pool.Config().MaxConns, int32(10); got != want {
		t.Errorf("MaxConns = %d, want the default %d", got, want)
	}
}

func TestOpenRejectsZeroConfig(t *testing.T) {
	if _, err := db.Open(t.Context(), db.Config{}); err == nil {
		t.Error("Open(zero Config) error = nil, want an error")
	}
	if _, err := db.OpenListener(t.Context(), db.Config{}); err == nil {
		t.Error("OpenListener(zero Config) error = nil, want an error")
	}
}

func TestOpenListenerReceivesNotify(t *testing.T) {
	src := dbtest.New(t)
	cfg, err := db.Options{URL: dbtest.URL(t, src)}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	listener, err := db.OpenListener(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close(ctx) }()
	if _, err := listener.Exec(ctx, "LISTEN bai_test"); err != nil {
		t.Fatal(err)
	}
	if _, err := src.Exec(ctx, "SELECT pg_notify('bai_test', 'hello')"); err != nil {
		t.Fatal(err)
	}

	waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	n, err := listener.WaitForNotification(waitCtx)
	if err != nil {
		t.Fatalf("WaitForNotification() error = %v", err)
	}
	if n.Channel != "bai_test" || n.Payload != "hello" {
		t.Errorf("notification = %q %q, want bai_test hello", n.Channel, n.Payload)
	}
}
