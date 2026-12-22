package projectstore_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/project"
)

// projectSink keeps the total and the rows of an export.
type projectSink struct {
	total int
	rows  []project.Project
}

func (s *projectSink) Begin(total int) error { s.total = total; return nil }

func (s *projectSink) Write(item project.Project) error {
	s.rows = append(s.rows, item)
	return nil
}

func (s *projectSink) End() error { return nil }

func (e relationEnv) exportEntries(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_logs WHERE action_name = 'export_projects'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func exportInput() project.ExportInput {
	return project.ExportInput{Fields: project.ExportFields{project.ExportName, project.ExportID}}
}

// A member that reads the projects of the domain exports the rows the scoped search counts and
// leaves one audit entry; the domain of another scope is refused and leaves none.
func TestScopedExportMatchesTheSearch(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	e.project(t, d)
	e.project(t, d)
	ctx := e.actor(t, d)
	scope := []project.Scope{project.DomainScope(d)}
	found, err := e.s.ScopedSearch(ctx, scope, project.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	var sink projectSink
	if err := e.s.ScopedExport(ctx, scope, exportInput(), &sink); err != nil {
		t.Fatal(err)
	}
	if sink.total != found.Total || len(sink.rows) != found.Total || found.Total == 0 {
		t.Fatalf("export total %d, rows %d, search total %d, want the same number", sink.total, len(sink.rows), found.Total)
	}
	if got := e.exportEntries(t); got != 1 {
		t.Fatalf("audit entries = %d, want 1", got)
	}
	var refused projectSink
	other := []project.Scope{project.DomainScope(newDomain(t, e.pool))}
	err = e.s.ScopedExport(ctx, other, exportInput(), &refused)
	if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
		t.Fatalf("export of another domain = %v, want Forbidden", err)
	}
	if len(refused.rows) != 0 || e.exportEntries(t) != 1 {
		t.Fatalf("rows %d, entries %d, want no rows and still 1 entry", len(refused.rows), e.exportEntries(t))
	}
}

// A user without the global READ of projects is refused the admin export.
func TestGlobalExportRefusesAUserWithoutTheGlobalRead(t *testing.T) {
	e := newRelationEnv(t)
	d := newDomain(t, e.pool)
	e.project(t, d)
	var sink projectSink
	err := e.s.GlobalExport(e.actor(t, d), exportInput(), &sink)
	if kind, _ := errcode.KindOf(err); kind != errcode.Forbidden {
		t.Fatalf("admin export = %v, want Forbidden", err)
	}
	if len(sink.rows) != 0 || e.exportEntries(t) != 0 {
		t.Fatalf("rows %d, entries %d, want none", len(sink.rows), e.exportEntries(t))
	}
}
