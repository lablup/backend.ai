package main

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// stopCase is one kind of value a migration stops on.
type stopCase struct {
	// after is the version applied before sql, for data the schema of v1 cannot take.
	after int
	// sql puts the value into the data of the areas.
	sql []string
	// version is the migration that stops.
	version int
	// want is what the error says.
	want []string
}

// checkStops adds the value of each case to the data of every area, runs the migrations and checks
// that the migration of the case stops and says what the case wants.
//
// The test is skipped under -race: a case applies SQL files in one goroutine, and the cases made
// the package run into its time limit. The test-db job of CI runs them.
func checkStops(t *testing.T, cases map[string]stopCase) {
	t.Helper()
	if raceDetector {
		t.Skip("skipped under -race: the migrations run in one goroutine")
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.NewEmpty(t)
			ddl, err := readSchema(schemaDir(), freshSchema)
			if err != nil {
				t.Fatal(err)
			}
			loadRows(t, pool, target{schema: freshSchema, ddl: ddl, areas: areas(), now: time.Now()})
			sqlDB := stdlib.OpenDBFromPool(pool)
			t.Cleanup(func() { _ = sqlDB.Close() })
			if c.after != 0 {
				if err := migrate.UpFS(t.Context(), sqlDB, upToVersion(t, c.after)); err != nil {
					t.Fatal(err)
				}
			}
			for _, q := range c.sql {
				if _, err := pool.Exec(t.Context(), q); err != nil {
					t.Fatal(err)
				}
			}
			err = migrate.UpFS(t.Context(), sqlDB, mustAfter0001(t))
			if err == nil {
				t.Fatal("the migrations did not stop")
			}
			for _, want := range append([]string{fmt.Sprintf("version:%d)", c.version)}, c.want...) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not say %q: %v", want, err)
				}
			}
			for _, secret := range stopSecrets() {
				if strings.Contains(err.Error(), secret) {
					t.Error("the error holds a secret")
				}
			}
		})
	}
}

// upToVersion is the migrations after 0001 up to version.
func upToVersion(t *testing.T, version int) fs.FS {
	t.Helper()
	all := mustAfter0001(t)
	names, err := fs.Glob(all, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	files := fstest.MapFS{}
	for _, name := range names {
		if name >= fmt.Sprintf("%04d", version+1) {
			continue
		}
		data, err := fs.ReadFile(all, name)
		if err != nil {
			t.Fatal(err)
		}
		files[name] = &fstest.MapFile{Data: data}
	}
	return files
}
