package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/manager/app"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// migrated is a v1 database of kind with the rows of the areas, after the migrations.
func migrated(t *testing.T, kind schemaKind) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.NewEmpty(t)
	args := []string{"-schema", string(kind), "-database-url", dbtest.URL(t, pool), "-schema-dir", "schema"}
	if err := run(t.Context(), args, io.Discard, time.Now()); err != nil {
		t.Fatal(err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := migrate.UpFS(t.Context(), sqlDB, mustAfter0001(t)); err != nil {
		t.Fatal(err)
	}
	return pool
}

// startManager runs the assembly of the Manager on the database of pool and returns the URL of
// its login route.
func startManager(t *testing.T, pool *pgxpool.Pool) string {
	t.Helper()
	c, err := app.Options{ListenAddr: "127.0.0.1:0", Postgres: db.Options{URL: dbtest.URL(t, pool)}}.Complete()
	if err != nil {
		t.Fatal(err)
	}
	s, err := app.New(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Stop(context.Background()) })
	if err := s.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return "http://" + s.Addr().String() + "/api/v2/auth/login"
}
