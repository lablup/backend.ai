package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/postgres"
)

func TestOptionsComplete(t *testing.T) {
	tests := []struct {
		name    string
		opts    postgres.Options
		wantErr bool
	}{
		{name: "url only", opts: postgres.Options{URL: "postgres://u:p@localhost:5432/db"}},
		{name: "all fields", opts: postgres.Options{
			URL:       "postgres://u:p@localhost:5432/db",
			MaxConns:  4,
			ListenURL: "postgres://u:p@localhost:5433/db",
		}},
		{name: "missing url", opts: postgres.Options{}, wantErr: true},
		{name: "negative max conns", opts: postgres.Options{URL: "postgres://u@localhost/db", MaxConns: -1}, wantErr: true},
		{name: "invalid url", opts: postgres.Options{URL: "postgres://u@localhost:notaport/db"}, wantErr: true},
		{name: "invalid listen url", opts: postgres.Options{URL: "postgres://u@localhost/db", ListenURL: "postgres://u@localhost:notaport/db"}, wantErr: true},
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
	cfg, err := postgres.Options{URL: "postgres://u:p@127.0.0.1:1/db"}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := postgres.Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Open() must not connect: %v", err)
	}
	defer pool.Close()
	if got, want := pool.Config().MaxConns, int32(10); got != want {
		t.Errorf("MaxConns = %d, want the default %d", got, want)
	}
}

func TestOpenRejectsZeroConfig(t *testing.T) {
	if _, err := postgres.Open(t.Context(), postgres.Config{}); err == nil {
		t.Error("Open(zero Config) error = nil, want an error")
	}
	if _, err := postgres.OpenListener(t.Context(), postgres.Config{}); err == nil {
		t.Error("OpenListener(zero Config) error = nil, want an error")
	}
}

func openTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	src := dbtest.New(t)
	cfg, err := postgres.Options{URL: dbtest.URL(t, src), MaxConns: 3}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := postgres.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if got := pool.Config().MaxConns; got != 3 {
		t.Errorf("MaxConns = %d, want 3", got)
	}
	return pool
}

func TestInTxCommit(t *testing.T) {
	pool := openTestPool(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "CREATE TABLE intx_t (id int PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	err := postgres.InTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO intx_t (id) VALUES (1)")
		return err
	})
	if err != nil {
		t.Fatalf("InTx() error = %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM intx_t").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("rows after commit = %d, want 1", n)
	}
}

func TestInTxRollback(t *testing.T) {
	pool := openTestPool(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "CREATE TABLE intx_t (id int PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	errBoom := errors.New("boom")

	err := postgres.InTx(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO intx_t (id) VALUES (1)"); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("InTx() error = %v, want %v", err, errBoom)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM intx_t").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("rows after rollback = %d, want 0", n)
	}
}

func TestInTxRollbackOnPanic(t *testing.T) {
	pool := openTestPool(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "CREATE TABLE intx_t (id int PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		_ = postgres.InTx(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "INSERT INTO intx_t (id) VALUES (1)"); err != nil {
				return err
			}
			panic("boom")
		})
	}()
	if recovered != "boom" {
		t.Errorf("recovered = %v, want the panic of fn", recovered)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM intx_t").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("rows after panic = %d, want 0", n)
	}
}

func TestInTxCommitFailure(t *testing.T) {
	pool := openTestPool(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "CREATE TABLE intx_p (id int PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, "CREATE TABLE intx_c (id int PRIMARY KEY, p int REFERENCES intx_p (id) DEFERRABLE INITIALLY DEFERRED)"); err != nil {
		t.Fatal(err)
	}

	err := postgres.InTx(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO intx_c (id, p) VALUES (1, 99)")
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Fatalf("InTx() error = %v, want a foreign key violation at commit", err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM intx_c").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("rows after the failed commit = %d, want 0", n)
	}
}

func TestInTxReturnsTheErrorOfFn(t *testing.T) {
	pool := openTestPool(t)
	errBoom := errors.New("boom")
	err := postgres.InTx(t.Context(), pool, func(pgx.Tx) error { return errBoom })
	if err != errBoom {
		t.Errorf("InTx() error = %v, want the error of fn as is", err)
	}
}

func TestOpenListenerReceivesNotify(t *testing.T) {
	src := dbtest.New(t)
	cfg, err := postgres.Options{URL: dbtest.URL(t, src)}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	listener, err := postgres.OpenListener(ctx, cfg)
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

func TestInTxValue(t *testing.T) {
	pool := openTestPool(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, "CREATE TABLE intx_t (id int PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	got, err := postgres.InTxValue(ctx, pool, func(tx pgx.Tx) (int, error) {
		var id int
		err := tx.QueryRow(ctx, "INSERT INTO intx_t (id) VALUES (5) RETURNING id").Scan(&id)
		return id, err
	})
	if err != nil || got != 5 {
		t.Fatalf("InTxValue() = %d, %v, want 5, nil", got, err)
	}

	errBoom := errors.New("boom")
	got, err = postgres.InTxValue(ctx, pool, func(tx pgx.Tx) (int, error) {
		if _, err := tx.Exec(ctx, "INSERT INTO intx_t (id) VALUES (6)"); err != nil {
			return 0, err
		}
		return 6, errBoom
	})
	if !errors.Is(err, errBoom) || got != 0 {
		t.Fatalf("InTxValue() = %d, %v, want 0, boom", got, err)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM intx_t").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("rows = %d, want 1 after the rollback", n)
	}
}
