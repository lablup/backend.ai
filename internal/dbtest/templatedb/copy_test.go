package templatedb_test

import (
	"context"
	"crypto/rand"
	"io"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/templatedb"
	"github.com/lablup/backend.ai/internal/dbtest/testdb"
)

// lockBound bounds a copy that must not wait for the lock of its template.
const lockBound = 30 * time.Second

// A database of a template that exists, as dbtest.New takes one, is copied while another session
// holds the lock of the template.
func TestACopyOfATemplateDoesNotTakeItsLock(t *testing.T) {
	t.Parallel()
	tmpl := templateOfThreeRows(t)
	testdb.New(t, tmpl)

	admin, err := pgx.Connect(t.Context(), testdb.AdminURL(t))
	require.NoError(t, err)
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	require.NoError(t, testdb.Lock(t.Context(), admin, tmpl.Name))
	// Closing the connection releases the lock, so a copy that waits for it ends.
	release := time.AfterFunc(lockBound, func() { disconnect(admin.PgConn().Conn()) })

	testdb.New(t, testdb.Template{Name: tmpl.Name})

	require.True(t, release.Stop(), "the copy waited for the lock of the template")
}

// disconnect closes the network connection of a session, which ends it.
func disconnect(conn io.Closer) {
	defer func() { _ = conn.Close() }()
}

// Copies that start while their template does not exist yet are all taken from the complete one.
func TestCopiesStartedBeforeATemplateIsBuiltHoldAllOfIt(t *testing.T) {
	t.Parallel()
	tmpl := templateOfThreeRows(t)
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := testdb.New(t, tmpl)
			var n int
			require.NoError(t, pool.QueryRow(t.Context(), "SELECT count(*) FROM a").Scan(&n))
			require.Equal(t, 3, n)
		})
	}
}

// templateOfThreeRows is a template of its own, dropped on cleanup, whose build takes long enough
// for other copies to start during it.
func templateOfThreeRows(t *testing.T) testdb.Template {
	t.Helper()
	// Skips the test before it registers a cleanup that needs the server: a skip in a cleanup
	// leaves the test without a result line.
	testdb.AdminURL(t)
	// The content, and so the name of the template, is new in every run.
	sql := "-- +goose Up\n-- " + rand.Text() + "\nCREATE TABLE a (id int);\nSELECT pg_sleep(0.5);\n" +
		"INSERT INTO a VALUES (1), (2), (3);\n"
	tmpl, err := templatedb.Of(fstest.MapFS{"0001_a.sql": {Data: []byte(sql)}})
	require.NoError(t, err)
	t.Cleanup(func() { dropTemplate(t, tmpl.Name) })
	return tmpl
}
