package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// cleanupTimeout bounds the removal of what a run made, which goes on after an interrupt.
	cleanupTimeout = 2 * time.Minute
	// readyTimeout bounds the wait for the Manager to start and to answer a request.
	readyTimeout = 2 * time.Minute
	// stopWait is how long a process has to end after its signal before it is killed.
	stopWait = 30 * time.Second
)

// command is a process in a group of its own, so a signal of the terminal reaches this process
// only. When ctx ends the whole group gets SIGINT.
func command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) }
	cmd.WaitDelay = stopWait
	return cmd
}

// output runs cmd and returns what it prints, with its error output in the error.
func output(cmd *exec.Cmd) (string, error) {
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", strings.Join(cmd.Args[:2], " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// ErrDatabaseURL is a server URL that is not a PostgreSQL URL. It holds nothing of the URL: even
// the reason a parser gives can quote a part of the password.
var ErrDatabaseURL = errors.New("the database URL is not a postgres:// URL that can be read")

// database is a database of one run on a server.
type database struct{ server, name string }

// url is the URL of the database.
func (d database) url() (string, error) {
	u, err := url.Parse(d.server)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", ErrDatabaseURL
	}
	u.Path = "/" + d.name
	// A database named in the query would be used in place of the one of the path.
	query := u.Query()
	query.Del("dbname")
	query.Del("database")
	u.RawQuery = query.Encode()
	return u.String(), nil
}

// create makes the database. An interrupt does not cut it: the server could make the database
// after the statement was given up, and it would stay.
func (d database) create(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	return d.exec(ctx, "CREATE DATABASE "+pgx.Identifier{d.name}.Sanitize())
}

// drop drops the database. It goes on after an interrupt.
func (d database) drop() error {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	return d.exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d.name}.Sanitize()+" WITH (FORCE)")
}

func (d database) exec(ctx context.Context, query string) error {
	conn, err := pgx.Connect(ctx, d.server)
	if err != nil {
		return fmt.Errorf("connect to the server: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	if _, err := conn.Exec(ctx, query); err != nil {
		return fmt.Errorf("%s: %w", query, err)
	}
	return nil
}
