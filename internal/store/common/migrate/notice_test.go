package migrate_test

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/store/common/migrate"
)

// handlerFunc is a slog.Handler that passes every record to a function.
type handlerFunc func(slog.Record)

func (handlerFunc) Enabled(context.Context, slog.Level) bool { return true }

func (f handlerFunc) Handle(_ context.Context, r slog.Record) error {
	f(r)
	return nil
}

func (f handlerFunc) WithAttrs([]slog.Attr) slog.Handler { return f }

func (f handlerFunc) WithGroup(string) slog.Handler { return f }

func TestOpenLogsTheNoticesOfAMigration(t *testing.T) {
	pool := dbtest.NewEmpty(t)
	var mu sync.Mutex
	var messages, details []string
	previous := slog.Default()
	slog.SetDefault(slog.New(handlerFunc(func(r slog.Record) {
		mu.Lock()
		defer mu.Unlock()
		messages = append(messages, r.Message)
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "detail" {
				details = append(details, a.Value.String())
			}
			return true
		})
	})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	db := migrate.Open(pool.Config().ConnConfig)
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.ExecContext(t.Context(), `DO $$ BEGIN RAISE NOTICE 'left out % rows', 3; END $$`); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(messages) != 1 || messages[0] != "migration notice" {
		t.Fatalf("messages = %v, want one constant message", messages)
	}
	if len(details) != 1 || !strings.Contains(details[0], "left out 3 rows") {
		t.Fatalf("details = %v, want the text of the notice", details)
	}
}
