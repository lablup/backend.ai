// Package postgres opens the connection pool and the LISTEN connection and runs a
// transaction. It is shared by the manager and the worker; a store package of an
// entity owns the SQL.
package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	defaultMaxConns      int32 = 10
	defaultStandbyMaxLag       = 5 * time.Second
	defaultProbeInterval       = time.Second
)

// Options is the input of a connection. Complete fills the defaults and checks it.
type Options struct {
	// URL is the connection URL of the pool. Required.
	URL string
	// MaxConns is the pool size limit of one server. Zero means the default (10).
	MaxConns int32
	// ListenURL is the direct connection URL for LISTEN, one that does not go through
	// a connection pooler. Empty means URL.
	ListenURL string
	// StandbyURL is the connection URL of the standby that serves the reads declared
	// ReadStandby. Empty means no standby: every read runs on the primary.
	StandbyURL string
	// StandbyApplicationName is the application_name the standby connects to the primary
	// with. The primary reports the replay lag of that connection in
	// pg_stat_replication. Required with StandbyURL.
	StandbyApplicationName string
	// StandbyMaxLag is the replay lag of the standby, and the age of its replay position,
	// over which reads go to the primary. Zero means the default (5s).
	StandbyMaxLag time.Duration
	// StandbyProbeInterval is how often the server reads the replay position of the
	// standby. Zero means the default (1s). It must not exceed StandbyMaxLag.
	StandbyProbeInterval time.Duration
}

// Config is the completed form of Options. Build it with Options.Complete.
type Config struct {
	pool          *pgxpool.Config
	listen        *pgx.ConnConfig
	standby       *pgxpool.Config
	standbyApp    string
	standbyMaxLag time.Duration
	probeInterval time.Duration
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
	c := Config{pool: pool, listen: listen}
	if o.StandbyURL == "" {
		return c, nil
	}
	if o.StandbyApplicationName == "" {
		return Config{}, errors.New("postgres standby application name is required with a standby url")
	}
	if o.StandbyMaxLag < 0 || o.StandbyProbeInterval < 0 {
		return Config{}, errors.New("postgres standby max lag and probe interval must not be negative")
	}
	if o.StandbyMaxLag == 0 {
		o.StandbyMaxLag = defaultStandbyMaxLag
	}
	if o.StandbyProbeInterval == 0 {
		o.StandbyProbeInterval = min(defaultProbeInterval, o.StandbyMaxLag)
	}
	if o.StandbyProbeInterval > o.StandbyMaxLag {
		return Config{}, fmt.Errorf("postgres standby probe interval %s exceeds the max lag %s", o.StandbyProbeInterval, o.StandbyMaxLag)
	}
	standby, err := pgxpool.ParseConfig(o.StandbyURL)
	if err != nil {
		return Config{}, fmt.Errorf("parse postgres standby url: %w", err)
	}
	standby.MaxConns = o.MaxConns
	c.standby = standby
	c.standbyApp = o.StandbyApplicationName
	c.standbyMaxLag = o.StandbyMaxLag
	c.probeInterval = o.StandbyProbeInterval
	return c, nil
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
	return pgx.BeginFunc(ctx, pool, fn)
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

// InReadTxValue runs fn in a REPEATABLE READ READ ONLY transaction (BEP-1094), like
// InTxValue. The permission decision and the data of a read come from one snapshot, on the
// primary and on the standby.
func InReadTxValue[T any](ctx context.Context, pool *pgxpool.Pool, fn func(pgx.Tx) (T, error)) (T, error) {
	var out T
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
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
