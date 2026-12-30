package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// schemaReport is the result of the upgrade of one schema.
type schemaReport struct {
	kind schemaKind
	// times is the times of the migration files, longest first.
	times timing
	// empty is the v1 tables with no row before the migrations.
	empty []string
	// tables is the rows of each table after the migrations.
	tables []tableCount
	// rows is the number of rows of the data whose wants were checked.
	rows       int
	mismatches []string
	logins     []loginResult
}

// loginResult is a login and what the Manager answered.
type loginResult struct{ want, got loginCase }

func (r schemaReport) failedLogins() int {
	var n int
	for _, l := range r.logins {
		if l.got != l.want {
			n++
		}
	}
	return n
}

// write adds the text of r to b. err is what ended the upgrade of the schema.
func (r schemaReport) write(b *strings.Builder, l limits, err error) {
	fmt.Fprintf(b, "\n# schema %s\n", r.kind)
	if r.times.total > 0 {
		b.WriteString("\n## migration times, by file\n")
		byName := r.times
		byName.files = slices.SortedFunc(slices.Values(r.times.files), func(x, y fileTime) int { return cmp.Compare(x.name, y.name) })
		b.WriteString(strings.TrimPrefix(byName.report(l), timingHeading))
	}
	fmt.Fprintf(b, "\n## v1 tables with no row (%d)\n", len(r.empty))
	for _, t := range r.empty {
		fmt.Fprintln(b, t)
	}
	b.WriteString("\n## rows of each table after the migrations\n")
	for _, t := range r.tables {
		fmt.Fprintf(b, "%s\t%d\n", t.table, t.rows)
	}
	fmt.Fprintf(b, "\n## values: %d rows checked, %d differences\n", r.rows, len(r.mismatches))
	for _, m := range r.mismatches {
		fmt.Fprintln(b, m)
	}
	fmt.Fprintf(b, "\n## logins: %d, %d not as wanted\n", len(r.logins), r.failedLogins())
	for _, l := range r.logins {
		fmt.Fprintf(b, "%s\t%s", l.got.user, answer(l.got))
		if l.got != l.want {
			fmt.Fprintf(b, "\twant %s", answer(l.want))
		}
		b.WriteString("\n")
	}
	if err != nil {
		fmt.Fprintf(b, "\nfailed: %v\n", err)
	}
}

func answer(c loginCase) string {
	return strings.TrimSpace(strconv.Itoa(c.status) + " " + c.step)
}

// migrationTimes is the times of the files `manager migrate up` applied to the database of pool.
// A file ends where the next one begins, and the last one now. failure is the error of the command:
// with one, the time of the last applied file includes the failed one, and the times name the
// failed file also when they cannot be read.
func migrationTimes(ctx context.Context, pool *pgxpool.Pool, failure error) (timing, error) {
	files, err := after0001()
	if err != nil {
		return timing{}, err
	}
	names, err := fs.Glob(files, "*.sql")
	if err != nil {
		return timing{}, err
	}
	applied, err := appliedFiles(ctx, pool)
	if err != nil && failure == nil {
		return timing{}, err
	}
	var t timing
	for i, a := range applied {
		end := a.Now
		if i+1 < len(applied) {
			end = applied[i+1].Began
		}
		name, ok := fileOfVersion(names, a.Version)
		if !ok {
			return timing{}, errors.New("an applied migration has no file")
		}
		t.files = append(t.files, fileTime{name: name, took: end.Sub(a.Began)})
	}
	if failure != nil {
		t.failed = fileTime{name: failedFile(names, len(applied), failure.Error())}
	}
	slices.SortStableFunc(t.files, func(a, b fileTime) int { return cmp.Compare(b.took, a.took) })
	return t, nil
}

func appliedFiles(ctx context.Context, pool *pgxpool.Pool) ([]appliedFile, error) {
	rows, err := pool.Query(ctx, `SELECT version_id, tstamp, now()::timestamp FROM public.goose_db_version
WHERE version_id > 1 ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("read the applied migrations: %w", err)
	}
	applied, err := pgx.CollectRows(rows, pgx.RowToStructByPos[appliedFile])
	if err != nil {
		return nil, fmt.Errorf("read the applied migrations: %w", err)
	}
	return applied, nil
}

// unknownFile stands for the failed file when neither the error nor the record tells it.
const unknownFile = "before a file started or in the first one"

// failedFile is the file that the error of goose names by its version, else the one after the
// applied ones.
func failedFile(names []string, applied int, message string) string {
	if m := regexp.MustCompile(`partial migration error \(type:\w+,version:(\d+)\)`).FindStringSubmatch(message); m != nil {
		version, err := strconv.ParseInt(m[1], 10, 64)
		if name, ok := fileOfVersion(names, version); err == nil && ok {
			return name
		}
	}
	if applied > 0 && applied < len(names) {
		return names[applied]
	}
	return unknownFile
}

// appliedFile is a row of the record of goose.
type appliedFile struct {
	Version    int64
	Began, Now time.Time
}

func fileOfVersion(names []string, version int64) (string, bool) {
	prefix := fmt.Sprintf("%04d_", version)
	i := slices.IndexFunc(names, func(n string) bool { return strings.HasPrefix(n, prefix) })
	if i < 0 {
		return "", false
	}
	return names[i], true
}
