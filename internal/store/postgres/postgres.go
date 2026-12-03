// Package postgres opens the connection pool and the LISTEN connection and runs a
// transaction. It is shared by the manager and the worker; a store package of an
// entity owns the SQL.
package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultMaxConns int32 = 10

// Options is the input of a connection. Complete fills the defaults and checks it.
type Options struct {
	// URL is the connection URL of the pool. Required.
	URL string
	// MaxConns is the pool size limit of one server. Zero means the default (10).
	MaxConns int32
	// ListenURL is the direct connection URL for LISTEN, one that does not go through
	// a connection pooler. Empty means URL.
	ListenURL string
}

// Config is the completed form of Options. Build it with Options.Complete.
type Config struct {
	pool   *pgxpool.Config
	listen *pgx.ConnConfig
}

// Complete fills the defaults and validates the URLs.
func (o Options) Complete() (Config, error) {
	if o.URL == "" {
		return Config{}, errors.New("postgres url is required")
	}
	if o.MaxConns < 0 {
		return Config{}, fmt.Errorf("postgres max conns must not be negative: %d", o.MaxConns)
	}
	if o.MaxConns == 0 {
		o.MaxConns = defaultMaxConns
	}
	if o.ListenURL == "" {
		o.ListenURL = o.URL
	}
	pool, err := pgxpool.ParseConfig(o.URL)
	if err != nil {
		return Config{}, fmt.Errorf("parse postgres url: %w", err)
	}
	pool.MaxConns = o.MaxConns
	listen, err := pgx.ParseConfig(o.ListenURL)
	if err != nil {
		return Config{}, fmt.Errorf("parse postgres listen url: %w", err)
	}
	return Config{pool: pool, listen: listen}, nil
}

// Open opens the connection pool. It does not connect until the first use, so an
// unreachable server shows up as the error of the first query.
func Open(ctx context.Context, c Config) (*pgxpool.Pool, error) {
	if c.pool == nil {
		return nil, errors.New("postgres config is not completed")
	}
	pool, err := pgxpool.NewWithConfig(ctx, c.pool.Copy())
	if err != nil {
		return nil, fmt.Errorf("open postgres pool: %w", err)
	}
	return pool, nil
}

// OpenListener opens a direct connection apart from the pool, for LISTEN and
// WaitForNotification. The caller closes it.
func OpenListener(ctx context.Context, c Config) (*pgx.Conn, error) {
	if c.listen == nil {
		return nil, errors.New("postgres config is not completed")
	}
	conn, err := pgx.ConnectConfig(ctx, c.listen.Copy())
	if err != nil {
		return nil, fmt.Errorf("open postgres listener: %w", err)
	}
	return conn, nil
}

// InTx runs fn in a transaction. It commits when fn returns nil, and rolls back when
// fn returns an error or panics. The error of fn is returned as is.
func InTx(ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	// Rollback after Commit is a no-op that returns pgx.ErrTxClosed.
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// InTxValue is InTx for a function that returns a value. The value is the zero value
// when the transaction does not commit.
func InTxValue[T any](ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) (T, error)) (T, error) {
	var out T
	err := InTx(ctx, pool, func(tx pgx.Tx) error {
		v, err := fn(tx)
		if err != nil {
			return err
		}
		out = v
		return nil
	})
	if err != nil {
		var zero T
		return zero, err
	}
	return out, nil
}
