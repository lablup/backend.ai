package app

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// MigrateCommand is the first argument of the admin command that applies the migrations.
const MigrateCommand = "migrate"

// MigrateMain runs `manager migrate up` for cmd/manager and returns the exit code. args follow
// the word migrate.
func MigrateMain(args []string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runMigrate(ctx, args, migrateProcess{getenv: os.Getenv, stdout: os.Stdout, stderr: os.Stderr})
}

// defaultMigrateLockWait is the default of --lock-wait: a migration that rewrites a large table
// can hold the lock for a long time.
const defaultMigrateLockWait = 30 * time.Minute

// migrateUsage is printed for a missing or an unknown subcommand of `manager migrate`.
const migrateUsage = "usage: manager migrate up [flags]"

// migrateProcess is what runMigrate takes from the operating system.
type migrateProcess struct {
	getenv         func(string) string
	stdout, stderr io.Writer
}

// runMigrate runs `manager migrate up` and returns the exit code. It runs outside the server on
// the same flags: it applies the migration files that are not applied to the database of the
// configured URL (`-postgres-listen-url`, else `-postgres-url`, which is a direct connection),
// in the order of their versions, and prints the files it applied. It holds a session advisory
// lock of the database, so two runs at once apply in turn: a run waits for the lock for --lock-wait (default 30m, which the
// tries every 5 s can exceed, `migrate.UpApplied`) and fails when it is still held. A database that is up to date is not
// changed, so a second run applies nothing. A database that alembic made is taken over at the
// head of 26.10, from 0002; at any other alembic_version the run fails (`store/common/migrate`). Some migrations need the manager and the worker
// stopped (`migrations/AGENTS.md`); stop them before the run.
func runMigrate(ctx context.Context, args []string, p migrateProcess) int {
	stdout, stderr := p.stdout, p.stderr
	if len(args) == 0 || args[0] != "up" {
		_, _ = fmt.Fprintln(stderr, migrateUsage)
		return 2
	}
	var lockWait time.Duration
	parsed, err := parseOptionsWith(args[1:], p.getenv, stderr, commandFlags{usage: migrateUsage, extra: func(fs *flag.FlagSet) {
		fs.DurationVar(&lockWait, "lock-wait", defaultMigrateLockWait, "time to wait for another migrate run to release the database lock; the lock is tried every 5s, so the wait can be a few seconds longer")
	}})
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: invalid options: %v\n", err)
		return 2
	}
	if len(parsed.rest) > 0 {
		_, _ = fmt.Fprintf(stderr, "migrate: unexpected arguments %q\n%s\n", parsed.rest, migrateUsage)
		return 2
	}
	c, err := parsed.options.Complete()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: invalid options: %v\n", err)
		return 2
	}
	cfg, err := c.postgres.DirectConnConfig()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: %v\n", err)
		return 1
	}
	conn := migrate.Open(cfg)
	defer func() { _ = conn.Close() }()
	applied, err := migrate.UpApplied(ctx, conn, lockWait)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: %v\n", err)
		return 1
	}
	if len(applied) == 0 {
		_, _ = fmt.Fprintln(stdout, "no migration to apply")
		return 0
	}
	for _, v := range applied {
		_, _ = fmt.Fprintf(stdout, "applied %s\n", v)
	}
	_, _ = fmt.Fprintf(stdout, "applied %d migrations\n", len(applied))
	return 0
}
