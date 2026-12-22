package userstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// userSink keeps the total and the rows of an export.
type userSink struct {
	total int
	rows  []user.User
}

func (s *userSink) Begin(total int) error { s.total = total; return nil }

func (s *userSink) Write(item user.User) error {
	s.rows = append(s.rows, item)
	return nil
}

func (s *userSink) End() error { return nil }

func (e env) exportEntries(t *testing.T) int {
	t.Helper()
	return e.count(t, `SELECT count(*) FROM audit_logs WHERE action_name = 'export_users'`)
}

func exportInput() user.ExportInput {
	return user.ExportInput{Fields: user.ExportFields{user.ExportEmail, user.ExportID}}
}

// A member that reads the users of the domain exports the rows the scoped search counts and leaves
// one audit entry; the domain of another scope is refused and leaves none.
func TestScopedExportMatchesTheSearch(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	e.insertUser(t, d)
	e.insertUser(t, d)
	ctx := e.actor(t, d)
	scope := []user.Scope{user.DomainScope(d)}
	found, err := e.store.ScopedSearch(ctx, scope, user.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	var sink userSink
	if err := e.store.ScopedExport(ctx, scope, exportInput(), &sink); err != nil {
		t.Fatal(err)
	}
	if sink.total != found.Total || len(sink.rows) != found.Total || found.Total == 0 {
		t.Fatalf("export total %d, rows %d, search total %d, want the same number", sink.total, len(sink.rows), found.Total)
	}
	if got := e.exportEntries(t); got != 1 {
		t.Fatalf("audit entries = %d, want 1", got)
	}
	var refused userSink
	other := []user.Scope{user.DomainScope(newDomain(t, e.pool))}
	err = e.store.ScopedExport(ctx, other, exportInput(), &refused)
	if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
		t.Fatalf("export of another domain = %v, want Forbidden", err)
	}
	if len(refused.rows) != 0 || e.exportEntries(t) != 1 {
		t.Fatalf("rows %d, entries %d, want no rows and still 1 entry", len(refused.rows), e.exportEntries(t))
	}
}

// A user without the global READ of users is refused the admin export.
func TestGlobalExportRefusesAUserWithoutTheGlobalRead(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	e.insertUser(t, d)
	var sink userSink
	err := e.store.GlobalExport(e.actor(t, d), exportInput(), &sink)
	if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
		t.Fatalf("admin export = %v, want Forbidden", err)
	}
	if len(sink.rows) != 0 || e.exportEntries(t) != 0 {
		t.Fatalf("rows %d, entries %d, want none", len(sink.rows), e.exportEntries(t))
	}
}
