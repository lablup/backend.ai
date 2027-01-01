// Command dbtemplate builds the template database of the query tests on the server of
// TEST_DATABASE_URL, from the migrations and the rows of dbtest/seed/minimum, and prints its
// name. It builds nothing when the template exists. internal/dbtest runs it, so a test binary of
// queries does not contain the migrations, and the go command keeps its stored result when a
// migration of another table changes.
//
// Usage, from any directory of the module:
//
//	go run ./tools/dbtemplate
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/seed/minimum"
	"github.com/lablup/backend.ai/internal/dbtest/templatedb"
	"github.com/lablup/backend.ai/internal/dbtest/testdb"
	"github.com/lablup/backend.ai/migrations"
)

// buildTimeout bounds the wait for the lock of the template and the build. It is shorter than the
// wait of internal/dbtest, whose cancel stops `go run` and not this process.
const buildTimeout = 8 * time.Minute

func main() {
	if err := run(context.Background(), os.Getenv("TEST_DATABASE_URL"), os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "dbtemplate:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, adminURL string, w io.Writer) error {
	if adminURL == "" {
		return errors.New("TEST_DATABASE_URL is not set")
	}
	// A cancel closes the connections, which releases the lock. A template that is not complete is
	// not marked as one, and the next build drops it.
	ctx, cancel := context.WithTimeout(ctx, buildTimeout)
	defer cancel()
	tmpl, err := templatedb.WithRows(migrations.Files, minimum.SQL())
	if err != nil {
		return err
	}
	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return fmt.Errorf("connect to TEST_DATABASE_URL: %w", err)
	}
	// Closing releases the lock.
	defer func() { _ = admin.Close(context.Background()) }()
	if err := testdb.Lock(ctx, admin, tmpl.Name); err != nil {
		return err
	}
	if err := tmpl.Ensure(ctx, admin); err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, tmpl.Name)
	return err
}
