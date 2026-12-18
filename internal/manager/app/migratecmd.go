package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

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
// in the order of their versions, and prints the files it applied. A database that is up to date
// is not changed, so a second run applies nothing.
func runMigrate(ctx context.Context, args []string, p migrateProcess) int {
	stdout, stderr := p.stdout, p.stderr
	if len(args) == 0 || args[0] != "up" {
		_, _ = fmt.Fprintln(stderr, migrateUsage)
		return 2
	}
	parsed, err := parseOptionsRest(args[1:], p.getenv, stderr, migrateUsage)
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
	pending, err := pendingVersions(ctx, conn)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: %v\n", err)
		return 1
	}
	if err := migrate.Up(ctx, conn); err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: %v\n", err)
		return 1
	}
	if len(pending) == 0 {
		_, _ = fmt.Fprintln(stdout, "no migration to apply")
		return 0
	}
	for _, v := range pending {
		_, _ = fmt.Fprintf(stdout, "applied %s\n", v)
	}
	_, _ = fmt.Fprintf(stdout, "applied %d migrations\n", len(pending))
	return 0
}

// pendingVersions lists the files that are not applied, in the order they are applied.
func pendingVersions(ctx context.Context, conn *sql.DB) ([]string, error) {
	all, err := migrate.Status(ctx, conn)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, m := range all {
		if !m.Applied {
			out = append(out, filepath.Base(m.Source))
		}
	}
	return out, nil
}
