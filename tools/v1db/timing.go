package main

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/lablup/backend.ai/internal/store/common/migrate"
	"github.com/lablup/backend.ai/migrations"
)

var (
	// ErrOverLimit is a run whose migrations all applied and took longer than a limit.
	ErrOverLimit = errors.New("the migrations are over a time limit")
	// ErrMigrationFailed is a run in which a migration failed.
	ErrMigrationFailed = errors.New("a migration failed")
)

const (
	defaultMaxTotal = 5 * time.Minute
	defaultMaxFile  = time.Minute
)

// timingHeading begins the text of a timing.
const timingHeading = "migration times, longest first\n"

// after0001 is the migrations without 0001, which makes what a v1 database already has.
func after0001() (fs.FS, error) {
	names, err := fs.Glob(migrations.Files, "*.sql")
	if err != nil {
		return nil, fmt.Errorf("list the migrations: %w", err)
	}
	files := fstest.MapFS{}
	for _, name := range names {
		if strings.HasPrefix(name, "0001_") {
			continue
		}
		data, err := fs.ReadFile(migrations.Files, name)
		if err != nil {
			return nil, fmt.Errorf("read the migration %s: %w", name, err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return files, nil
}

// limits are the longest a run may take and one file of it.
type limits struct{ total, file time.Duration }

// fileTime is the time one migration file took.
type fileTime struct {
	name string
	took time.Duration
}

// timing is the times of one run of the migrations.
type timing struct {
	// files is the applied files, longest first.
	files []fileTime
	total time.Duration
	// failed is the file that stopped the run, empty when err is not of a file.
	failed fileTime
	err    error
}

// timeMigrations applies the migrations of files to db and times each.
func timeMigrations(ctx context.Context, db *sql.DB, files fs.FS) timing {
	start := time.Now()
	results, err := migrate.UpResults(ctx, db, files)
	t := timing{total: time.Since(start), err: err}
	if partial, ok := errors.AsType[*goose.PartialError](err); ok {
		results, t.failed = partial.Applied, timeOf(partial.Failed)
	}
	for _, r := range results {
		t.files = append(t.files, timeOf(r))
	}
	slices.SortStableFunc(t.files, func(a, b fileTime) int { return cmp.Compare(b.took, a.took) })
	return t
}

func timeOf(r *goose.MigrationResult) fileTime {
	return fileTime{name: path.Base(r.Source.Path), took: r.Duration}
}

// report is the text of t against l.
func (t timing) report(l limits) string {
	var b strings.Builder
	b.WriteString(timingHeading)
	for _, f := range t.files {
		fmt.Fprintf(&b, "%s\t%s\n", f.name, f.took.Round(time.Millisecond))
	}
	fmt.Fprintf(&b, "total\t%s\n", t.total.Round(time.Millisecond))
	if t.err != nil {
		if t.failed.name != "" {
			fmt.Fprintf(&b, "failed: %s", t.failed.name)
			// The time is not known when the run is another process.
			if t.failed.took > 0 {
				fmt.Fprintf(&b, " after %s", t.failed.took.Round(time.Millisecond))
			}
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "error: %v\n", t.err)
	}
	for _, line := range t.over(l) {
		fmt.Fprintf(&b, "over the limit: %s\n", line)
	}
	return b.String()
}

// over names what took longer than l, with its time.
func (t timing) over(l limits) []string {
	var lines []string
	for _, f := range t.files {
		if f.took > l.file {
			lines = append(lines, fmt.Sprintf("%s took %s (limit %s)", f.name, f.took.Round(time.Millisecond), l.file))
		}
	}
	if t.total > l.total {
		lines = append(lines, fmt.Sprintf("the whole run took %s (limit %s)", t.total.Round(time.Millisecond), l.total))
	}
	return lines
}

// result is ErrMigrationFailed or ErrOverLimit, or nil. A failure comes before a time. An error
// before a file starts, such as of the connection or the lock, is neither. A connection lost while
// a file runs is a failed file.
func (t timing) result(l limits) error {
	if t.err != nil {
		if t.failed.name != "" {
			return fmt.Errorf("%w: %w", ErrMigrationFailed, t.err)
		}
		return fmt.Errorf("run the migrations: %w", t.err)
	}
	if over := t.over(l); len(over) > 0 {
		return fmt.Errorf("%w: %s", ErrOverLimit, strings.Join(over, "; "))
	}
	return nil
}

// write prints the report of t to out and keeps it in the file of name.
func (t timing) write(out io.Writer, name string, l limits) error {
	text := t.report(l)
	if _, err := io.WriteString(out, text); err != nil {
		return fmt.Errorf("print the report: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(name), 0o750); err != nil {
		return fmt.Errorf("make the directory of the report: %w", err)
	}
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		return fmt.Errorf("write the report: %w", err)
	}
	return nil
}
