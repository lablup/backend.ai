package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// postgresImage is the image of docker-compose.halfstack-main.yml.
	postgresImage = "postgres:16.3-alpine"
	// cleanupTimeout bounds the removal of what a run made, which goes on after an interrupt.
	cleanupTimeout = 2 * time.Minute
	// readyTimeout bounds the wait for PostgreSQL and the Manager to take connections.
	readyTimeout = 2 * time.Minute
	readyProbe   = 200 * time.Millisecond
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

// container is a PostgreSQL container that this run made.
type container struct{ id, password string }

// createContainer makes a container of name without starting it. A container that was not made,
// such as one whose name is taken, is not returned, so it is not removed.
func createContainer(ctx context.Context, name string) (container, error) {
	if _, err := output(command(ctx, "docker", "image", "inspect", "-f", "{{.Id}}", postgresImage)); err != nil {
		if _, err := output(command(ctx, "docker", "pull", postgresImage)); err != nil {
			return container{}, err
		}
	}
	password := rand.Text()
	// An interrupt does not cut `docker create`: the daemon could make the container after that,
	// and it would stay.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	create := command(ctx, "docker", "create", "--name", name, "--shm-size", "1g",
		"-e", "POSTGRES_PASSWORD", "-p", "127.0.0.1::5432", postgresImage)
	create.Env = append(os.Environ(), "POSTGRES_PASSWORD="+password)
	id, err := output(create)
	if err != nil {
		return container{}, err
	}
	return container{id: id, password: password}, nil
}

// start starts the container and returns the URL of its server once it takes connections.
func (c container) start(ctx context.Context) (string, error) {
	if _, err := output(command(ctx, "docker", "start", c.id)); err != nil {
		return "", err
	}
	address, err := output(command(ctx, "docker", "port", c.id, "5432/tcp"))
	if err != nil {
		return "", err
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword("postgres", c.password), Host: address, Path: "/postgres", RawQuery: "sslmode=disable"}
	return u.String(), waitForServer(ctx, u.String())
}

// waitForServer returns once the server of url takes a connection. The server that PostgreSQL
// runs while it makes its data directory does not listen on TCP.
func waitForServer(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, readyTimeout)
	defer cancel()
	for {
		err := ping(ctx, url)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for PostgreSQL: %w: %w", ctx.Err(), err)
		case <-time.After(readyProbe):
		}
	}
}

func ping(ctx context.Context, url string) error {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	return conn.Ping(ctx)
}

// remove removes the container and its volume.
func (c container) remove() error {
	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	_, err := output(command(ctx, "docker", "rm", "-f", "-v", c.id))
	return err
}

// database is a database of one run on a server.
type database struct{ server, name string }

// url is the URL of the database.
func (d database) url() (string, error) {
	u, err := url.Parse(d.server)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return "", ErrDatabaseURL
	}
	// A "/", "?" or "#" that is not encoded in a password ends the part of the host, and the URL
	// is read with no user: the rest of the password would be in the errors of the connection.
	if u.User == nil && strings.Contains(u.Path+u.RawQuery+u.Fragment, "@") {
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
