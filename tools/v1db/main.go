// Command v1db makes a v1 database of a test: the manager schema of 26.10.3, the rows of the areas
// and, with -bulk, many generated rows, in an empty database. With -migrate it applies the
// migrations and times them. `v1db upgrade` runs the whole upgrade on databases of its own, with
// `manager migrate up` and a login on the Manager. README.md says how the schema files are made.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// The exit codes of a run. A run that fails otherwise ends with exitFailed.
const (
	exitFailed          = 1
	exitOverLimit       = 2
	exitMigrationFailed = 3
	exitMismatch        = 4
)

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "v1db:", err)
		os.Exit(exitCode(err))
	}
}

// dispatch runs the command of args. The upgrade command ends on SIGINT, SIGTERM and SIGHUP and
// removes what it made. A SIGHUP that was ignored, as under nohup, stays ignored.
func dispatch(args []string) error {
	if len(args) > 0 && args[0] == upgradeCommand {
		signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
		if !signal.Ignored(syscall.SIGHUP) {
			signals = append(signals, syscall.SIGHUP)
		}
		ctx, stop := signal.NotifyContext(context.Background(), signals...)
		defer stop()
		// A write to a closed output is then an error that ends the run, not a signal that ends
		// the process before it removed anything.
		signal.Ignore(syscall.SIGPIPE)
		return runUpgrade(ctx, args[1:], os.Stdout, time.Now())
	}
	return run(context.Background(), args, os.Stdout, time.Now())
}

func exitCode(err error) int {
	switch {
	case errors.Is(err, ErrMigrationFailed):
		return exitMigrationFailed
	case errors.Is(err, ErrMismatch):
		return exitMismatch
	case onlyOverLimit(err):
		return exitOverLimit
	default:
		return exitFailed
	}
}

// onlyOverLimit reports whether every error of the tree of err is ErrOverLimit: a run that also
// failed otherwise, such as in a removal, did not only take too long.
func onlyOverLimit(err error) bool {
	if joined, ok := errors.AsType[interface {
		error
		Unwrap() []error
	}](err); ok {
		return !slices.ContainsFunc(joined.Unwrap(), func(e error) bool { return !onlyOverLimit(e) })
	}
	return errors.Is(err, ErrOverLimit)
}

// options are the flags of a run.
type options struct {
	schema, url, dir, report string
	bulk, migrate            bool
	size                     bulkSize
	limits                   limits
}

func parseOptions(args []string) (options, error) {
	o := options{size: defaultBulk()}
	flags := flag.NewFlagSet("v1db", flag.ContinueOnError)
	flags.StringVar(&o.schema, "schema", "", "schema to make: fresh (new install) or upgraded (from 26.4)")
	flags.StringVar(&o.url, "database-url", "", "URL of an empty database")
	flags.StringVar(&o.dir, "schema-dir", "tools/v1db/schema", "directory of the schema files")
	sharedFlags(flags, &o)
	flags.BoolVar(&o.migrate, "migrate", false, "apply the migrations and time each file")
	flags.StringVar(&o.report, "report", "tmp/v1db-times.txt", "file the times are kept in, with -migrate")
	if err := flags.Parse(args); err != nil {
		return options{}, err
	}
	if o.url == "" {
		return options{}, fmt.Errorf("-database-url is required")
	}
	var unused string
	flags.Visit(func(f *flag.Flag) {
		if (strings.HasPrefix(f.Name, "max-") || f.Name == "report") && !o.migrate {
			unused = f.Name + " needs -migrate"
		}
	})
	if unused != "" {
		return options{}, fmt.Errorf("-%s", unused)
	}
	return o.checked(flags)
}

// sharedFlags adds the flags of the bulk rows and the time limits.
func sharedFlags(flags *flag.FlagSet, o *options) {
	flags.BoolVar(&o.bulk, "bulk", false, "add the generated rows of the bulk size")
	flags.IntVar(&o.size.users, "bulk-users", o.size.users, "bulk users, with -bulk")
	flags.IntVar(&o.size.sessions, "bulk-sessions", o.size.sessions, "bulk sessions, with -bulk")
	flags.IntVar(&o.size.kernels, "bulk-kernels", o.size.kernels, "bulk kernels, with -bulk")
	flags.IntVar(&o.size.histories, "bulk-session-histories", o.size.histories, "bulk session histories, with -bulk")
	flags.IntVar(&o.size.auditLogs, "bulk-audit-logs", o.size.auditLogs, "bulk audit logs, with -bulk")
	flags.IntVar(&o.size.vfolders, "bulk-vfolders", o.size.vfolders, "bulk vfolders, with -bulk")
	flags.DurationVar(&o.limits.total, "max-total", defaultMaxTotal, "longest the migrations may take")
	flags.DurationVar(&o.limits.file, "max-file", defaultMaxFile, "longest one migration file may take")
}

// checked is the parsed options of flags with the values of the shared flags checked.
func (o options) checked(flags *flag.FlagSet) (options, error) {
	var unused string
	flags.Visit(func(f *flag.Flag) {
		if strings.HasPrefix(f.Name, "bulk-") && !o.bulk {
			unused = f.Name + " needs -bulk"
		}
	})
	if unused != "" {
		return options{}, fmt.Errorf("-%s", unused)
	}
	if o.limits.total < 0 || o.limits.file < 0 {
		return options{}, fmt.Errorf("-max-total and -max-file must not be negative")
	}
	if !o.bulk {
		o.size = bulkSize{}
	}
	return o, o.size.check()
}

func run(ctx context.Context, args []string, out io.Writer, now time.Time) (retErr error) {
	o, err := parseOptions(args)
	if err != nil {
		return err
	}
	defer func() { retErr = hideError(retErr, o.url) }()
	schema, err := parseSchema(o.schema)
	if err != nil {
		return err
	}
	ddl, err := readSchema(os.DirFS(o.dir), schema)
	if err != nil {
		return err
	}
	conn, err := pgx.Connect(ctx, o.url)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if err := addData(ctx, conn, o.target(schema, ddl, now), out); err != nil {
		return err
	}
	if !o.migrate {
		return nil
	}
	return runMigrations(ctx, conn, o, out)
}

// target is the database of schema with the rows of the areas and the bulk rows of o.
func (o options) target(schema schemaKind, ddl string, now time.Time) target {
	t := target{schema: schema, ddl: ddl, areas: areas(), now: now}
	if o.bulk {
		t.bulk = &o.size
	}
	return t
}

// addData loads t into the database of conn and prints what it added.
func addData(ctx context.Context, conn *pgx.Conn, t target, out io.Writer) error {
	n, err := load(ctx, conn, t)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "made the %s schema and added %d rows\n", t.schema, n); err != nil {
		return err
	}
	if t.bulk != nil {
		s := t.bulk
		_, err := fmt.Fprintf(out, "added the bulk rows: %d users, %d sessions, %d kernels, %d session histories, %d audit logs, %d vfolders\n",
			s.users, s.sessions, s.kernels, s.histories, s.auditLogs, s.vfolders)
		if err != nil {
			return err
		}
		// The planner of a database in use has statistics of its tables.
		if _, err := conn.Exec(ctx, "ANALYZE"); err != nil {
			return fmt.Errorf("analyze: %w", err)
		}
	}
	return nil
}

// runMigrations applies the migrations to the database of conn, keeps the times and checks them.
func runMigrations(ctx context.Context, conn *pgx.Conn, o options, out io.Writer) error {
	files, err := after0001()
	if err != nil {
		return err
	}
	db := stdlib.OpenDB(*conn.Config())
	defer func() { _ = db.Close() }()
	t := timeMigrations(ctx, db, files)
	t.err = hideError(t.err, o.url)
	if err := t.write(out, o.report, o.limits); err != nil {
		return errors.Join(err, t.result(o.limits))
	}
	return t.result(o.limits)
}

// schemaKind is which of the schema files a database is made of.
type schemaKind string

const (
	// freshSchema is a database that 26.10.3 installed.
	freshSchema schemaKind = "fresh"
	// upgradedSchema is a database that 26.4 installed and alembic upgraded to 26.10.3.
	upgradedSchema schemaKind = "upgraded"
)

func parseSchema(s string) (schemaKind, error) {
	switch k := schemaKind(s); k {
	case freshSchema, upgradedSchema:
		return k, nil
	default:
		return "", fmt.Errorf("-schema must be %s or %s, not %q", freshSchema, upgradedSchema, s)
	}
}

// readSchema reads the statements of the schema file of kind in the root of dir.
func readSchema(dir fs.FS, kind schemaKind) (string, error) {
	b, err := fs.ReadFile(dir, string(kind)+".sql")
	if err != nil {
		return "", fmt.Errorf("read the schema file: %w", err)
	}
	return string(b), nil
}
