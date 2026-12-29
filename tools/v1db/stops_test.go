package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// stopCase is one kind of value a migration stops on.
type stopCase struct {
	// sql puts the value into the data of the areas.
	sql []string
	// version is the migration that stops.
	version int
	// want is what the error says.
	want []string
}

// checkStops adds the value of each case to the data of every area, runs the migrations and checks
// that the migration of the case stops and says what the case wants.
func checkStops(t *testing.T, cases map[string]stopCase) {
	t.Helper()
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.NewEmpty(t)
			ddl, err := readSchema(schemaDir(), freshSchema)
			if err != nil {
				t.Fatal(err)
			}
			loadRows(t, pool, target{schema: freshSchema, ddl: ddl, areas: areas(), now: time.Now()})
			for _, q := range c.sql {
				if _, err := pool.Exec(t.Context(), q); err != nil {
					t.Fatal(err)
				}
			}
			sqlDB := stdlib.OpenDBFromPool(pool)
			t.Cleanup(func() { _ = sqlDB.Close() })
			err = migrate.UpFS(t.Context(), sqlDB, after0001(t))
			if err == nil {
				t.Fatal("the migrations did not stop")
			}
			for _, want := range append([]string{fmt.Sprintf("version:%d)", c.version)}, c.want...) {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("the error does not say %q: %v", want, err)
				}
			}
		})
	}
}
