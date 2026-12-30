package main

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// upgradeCommand is the first argument of the command that runs the whole upgrade.
const upgradeCommand = "upgrade"

// databaseEnv is the server the upgrade makes its databases on.
const databaseEnv = "TEST_DATABASE_URL"

// ErrMismatch is a run in which a value or a login is not as wanted.
var ErrMismatch = errors.New("the upgraded database is not as wanted")

func parseUpgradeOptions(args []string) (options, error) {
	o := options{size: defaultBulk()}
	flags := flag.NewFlagSet("v1db "+upgradeCommand, flag.ContinueOnError)
	bulkFlags(flags, &o)
	flags.StringVar(&o.dir, "schema-dir", "tools/v1db/schema", "directory of the schema files")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	return o.checked(flags)
}

// runUpgrade runs the upgrade of both schemas on the server of TEST_DATABASE_URL.
func runUpgrade(ctx context.Context, args []string, out io.Writer, now time.Time) (err error) {
	o, err := parseUpgradeOptions(args)
	if err != nil {
		return err
	}
	server := os.Getenv(databaseEnv)
	if server == "" {
		return fmt.Errorf("%s is required", databaseEnv)
	}
	dir, err := os.MkdirTemp("", "v1db-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	m, err := buildManager(ctx, dir)
	if err != nil {
		return err
	}
	u := upgrader{
		options: o, server: server, id: strings.ToLower(rand.Text())[:runIDLength], manager: m,
		areas: areas(), now: now, out: out, kinds: []schemaKind{freshSchema, upgradedSchema},
	}
	return u.run(ctx)
}

// runIDLength is the length of the id in the names of the databases of a run.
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

// run upgrades the schemas of kinds, prints the result and returns what failed. A schema that fails to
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
		r.write(&report, err)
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
	if _, werr := io.WriteString(u.out, report.String()); werr != nil {
		return errors.Join(err, fmt.Errorf("print the report: %w", werr))
	}
	return err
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
	if err := u.load(ctx, pool, ddl, r.kind); err != nil {
		return err
	}
	if u.loaded != nil {
		u.loaded(r.kind, pool)
	}
	if err := u.migrate(ctx, url, r.kind); err != nil {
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
	return nil
}

// load makes the v1 database.
func (u upgrader) load(ctx context.Context, pool *pgxpool.Pool, ddl string, kind schemaKind) error {
	if err := u.step(kind, "adding the data"); err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, pool.Config().ConnConfig)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	t := u.options.target(kind, ddl, u.now)
	t.areas = u.areas
	return addData(ctx, conn, t, u.out)
}

// migrate runs `manager migrate up` on the database of url. Every failure of the command, also
// of its connection or its lock wait, is ErrMigrationFailed.
func (u upgrader) migrate(ctx context.Context, url string, kind schemaKind) error {
	if err := u.step(kind, "running manager migrate up"); err != nil {
		return err
	}
	err := u.manager.migrate(ctx, url)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrMigrationFailed, err)
	}
	return nil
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
				for _, line := range strings.Split(err.Error(), "\n") {
					mismatches = append(mismatches, fmt.Sprintf("%s: %s: %s", a.name, r.name, line))
				}
			}
		}
	}
	return n, mismatches
}
