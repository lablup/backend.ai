package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// upgradeCommand is the first argument of the command that runs the whole upgrade.
const upgradeCommand = "upgrade"

// databaseEnv is the server the upgrade makes its databases on. Without it the upgrade runs a
// container of its own.
const databaseEnv = "TEST_DATABASE_URL"

// ErrMismatch is a run in which a value or a login is not as wanted.
var ErrMismatch = errors.New("the upgraded database is not as wanted")

func parseUpgradeOptions(args []string) (options, error) {
	o := options{size: defaultBulk()}
	flags := flag.NewFlagSet("v1db "+upgradeCommand, flag.ContinueOnError)
	sharedFlags(flags, &o)
	flags.StringVar(&o.dir, "schema-dir", "tools/v1db/schema", "directory of the schema files")
	flags.StringVar(&o.report, "report", "tmp/v1db-upgrade.txt", "file the result is kept in")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	return o.checked(flags)
}

// runUpgrade runs the upgrade of both schemas on the server of TEST_DATABASE_URL, or on a
// container it makes and removes.
func runUpgrade(ctx context.Context, args []string, out io.Writer, now time.Time) (retErr error) {
	o, err := parseUpgradeOptions(args)
	if err != nil {
		return err
	}
	// The result of an earlier run does not stay, and a path that cannot be written fails here.
	if err := writeReport(o.report, "result: not finished\n"); err != nil {
		return err
	}
	server := os.Getenv(databaseEnv)
	var upgrading bool
	// Deferred first, so it sees what the removals below return.
	defer func() {
		retErr = hideError(retErr, server)
		if retErr != nil && !upgrading {
			retErr = errors.Join(retErr, writeReport(o.report, fmt.Sprintf("failed before the upgrade: %v\nresult: failed\n", retErr)))
		}
	}()
	dir, err := os.MkdirTemp("", "v1db-")
	if err != nil {
		return err
	}
	defer func() { retErr = errors.Join(retErr, os.RemoveAll(dir)) }()
	id := strings.ToLower(rand.Text())[:runIDLength]
	if server == "" {
		name := "v1db-" + id
		if _, err := fmt.Fprintf(out, "starting the PostgreSQL container %s\n", name); err != nil {
			return err
		}
		c, err := createContainer(ctx, name)
		if err != nil {
			return err
		}
		defer func() { retErr = errors.Join(retErr, c.remove()) }()
		if server, err = c.start(ctx); err != nil {
			return err
		}
	}
	m, err := buildManager(ctx, dir)
	if err != nil {
		return err
	}
	u := upgrader{
		options: o, server: server, id: id, manager: m, areas: areas(), now: now, out: out,
		kinds: []schemaKind{freshSchema, upgradedSchema},
	}
	upgrading = true
	return u.run(ctx)
}

// runIDLength is the length of the id in the names of the container and the databases of a run.
const runIDLength = 8

// upgrader is one run of the upgrade.
type upgrader struct {
	options options
	// server is the URL of the PostgreSQL server the databases are made on.
	server, id string
	kinds      []schemaKind
	manager    manager
	areas      []area
	now        time.Time
	out        io.Writer
	// loaded and checked, when set, see the database of a schema before the migrations and after
	// the logins.
	loaded, checked func(schemaKind, *pgxpool.Pool)
}

// run upgrades the schemas of kinds, keeps the result and returns what failed. A schema that fails to
// migrate or is not as wanted does not stop the other one. An interrupt does, and a run it leaves a
// schema out of fails.
func (u upgrader) run(ctx context.Context) error {
	report := strings.Builder{}
	var errs []error
	for _, kind := range u.kinds {
		if err := ctx.Err(); err != nil {
			errs = append(errs, fmt.Errorf("%s was not run: %w", kind, err))
			break
		}
		r := schemaReport{kind: kind}
		err := u.upgrade(ctx, &r)
		r.write(&report, u.options.limits, hideError(err, u.server))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", kind, err))
		}
	}
	err := errors.Join(errs...)
	if err == nil {
		report.WriteString("\nresult: passed\n")
	} else {
		report.WriteString("\nresult: failed\n")
	}
	return errors.Join(err, u.keep(report.String()))
}

// keep prints the report and writes it to its file. One that fails does not stop the other.
func (u upgrader) keep(report string) error {
	_, err := io.WriteString(u.out, report)
	if err != nil {
		err = fmt.Errorf("print the report: %w", err)
	}
	return errors.Join(err, writeReport(u.options.report, report))
}

// writeReport writes report to the file of name.
func writeReport(name, report string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return fmt.Errorf("make the directory of the report: %w", err)
	}
	if err := os.WriteFile(name, []byte(report), 0o600); err != nil {
		return fmt.Errorf("write the report: %w", err)
	}
	return nil
}

func (u upgrader) step(kind schemaKind, what string) error {
	_, err := fmt.Fprintf(u.out, "%s: %s\n", kind, what)
	return err
}

// upgrade runs the upgrade of the schema of r on a database of its own and fills r.
func (u upgrader) upgrade(ctx context.Context, r *schemaReport) (err error) {
	ddl, err := readSchema(os.DirFS(u.options.dir), r.kind)
	if err != nil {
		return err
	}
	d := database{server: u.server, name: fmt.Sprintf("v1db_%s_%s", u.id, r.kind)}
	url, err := d.url()
	if err != nil {
		return err
	}
	// A database that was not made, such as one whose name is taken, is not dropped.
	if err := d.create(ctx); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, d.drop()) }()
	if err := ctx.Err(); err != nil {
		return err
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return fmt.Errorf("open the database: %w", err)
	}
	defer pool.Close()
	if err := u.load(ctx, pool, ddl, r); err != nil {
		return err
	}
	if u.loaded != nil {
		u.loaded(r.kind, pool)
	}
	if err := u.migrate(ctx, pool, url, r); err != nil {
		return err
	}
	if r.tables, err = countRows(ctx, pool); err != nil {
		return err
	}
	r.rows, r.mismatches = checkValues(ctx, pool, target{schema: r.kind, areas: u.areas, now: u.now})
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := u.logins(ctx, url, r); err != nil {
		return err
	}
	if u.checked != nil {
		u.checked(r.kind, pool)
	}
	if len(r.mismatches) > 0 || r.failedLogins() > 0 {
		return fmt.Errorf("%w: %d values and %d logins, see the report", ErrMismatch, len(r.mismatches), r.failedLogins())
	}
	return r.times.result(u.options.limits)
}

// load makes the v1 database and keeps the tables it left without a row.
func (u upgrader) load(ctx context.Context, pool *pgxpool.Pool, ddl string, r *schemaReport) error {
	if err := u.step(r.kind, "adding the data"); err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	t := u.options.target(r.kind, ddl, u.now)
	t.areas = u.areas
	if err := addData(ctx, conn, t, u.out); err != nil {
		return err
	}
	tables, err := countRows(ctx, pool)
	if err != nil {
		return err
	}
	for _, c := range tables {
		if c.rows == 0 {
			r.empty = append(r.empty, c.table)
		}
	}
	return nil
}

// migrate runs `manager migrate up` and reads the times of its files from the record of goose: a
// row is added in the transaction of its file and has the time that transaction began. Every
// failure of the command, also of its connection or its lock wait, is ErrMigrationFailed.
func (u upgrader) migrate(ctx context.Context, pool *pgxpool.Pool, url string, r *schemaReport) error {
	if err := u.step(r.kind, "running manager migrate up"); err != nil {
		return err
	}
	start := time.Now()
	err := u.manager.migrate(ctx, url)
	took := time.Since(start)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	times, readErr := migrationTimes(ctx, pool, err)
	r.times = times
	r.times.total, r.times.err = took, hideError(err, url)
	// A failed command stays ErrMigrationFailed also when its times cannot be read.
	if err != nil {
		return errors.Join(fmt.Errorf("%w: %w", ErrMigrationFailed, err), readErr)
	}
	return readErr
}

// logins starts the manager and logs in each user of loginCases.
func (u upgrader) logins(ctx context.Context, url string, r *schemaReport) (err error) {
	s, err := u.manager.serve(ctx, url)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, s.Stop()) }()
	if err := u.step(r.kind, "the manager started, logging in"); err != nil {
		return err
	}
	for _, c := range loginCases() {
		got, err := login(ctx, s.url, c.user+"@example.com")
		if err != nil {
			return err
		}
		got.user = c.user
		r.logins = append(r.logins, loginResult{want: c, got: got})
	}
	return nil
}

// checkValues checks the wants of every row of the areas of t and returns the number of rows and
// what differs, each with its area and row.
func checkValues(ctx context.Context, pool *pgxpool.Pool, t target) (int, []string) {
	var n int
	var mismatches []string
	for _, a := range t.areas {
		for _, r := range a.rows {
			if r.only != "" && r.only != t.schema {
				continue
			}
			n++
			if err := checkRow(ctx, pool, r, t.now); err != nil {
				text := err.Error()
				// Other differences hold the values of the data, which stay.
				if _, ok := errors.AsType[*pgconn.ConnectError](err); ok {
					text = hideServer(text, pool.Config().ConnString())
				}
				for _, line := range strings.Split(text, "\n") {
					mismatches = append(mismatches, fmt.Sprintf("%s: %s: %s", a.name, r.name, line))
				}
			}
		}
	}
	return n, mismatches
}

// tableCount is the number of rows of a table of the public schema.
type tableCount struct {
	table string
	rows  int
}

func countRows(ctx context.Context, pool *pgxpool.Pool) ([]tableCount, error) {
	rows, err := pool.Query(ctx, "SELECT tablename::text FROM pg_catalog.pg_tables WHERE schemaname = 'public' ORDER BY 1")
	if err != nil {
		return nil, fmt.Errorf("list the tables: %w", err)
	}
	tables, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("list the tables: %w", err)
	}
	counts := make([]tableCount, len(tables))
	for i, t := range tables {
		counts[i].table = t
		query := "SELECT count(*) FROM " + pgx.Identifier{"public", t}.Sanitize()
		if err := pool.QueryRow(ctx, query).Scan(&counts[i].rows); err != nil {
			return nil, fmt.Errorf("count %s: %w", t, err)
		}
	}
	return counts, nil
}
