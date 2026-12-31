package sessionstore_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/session"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	sessionstore "github.com/lablup/backend.ai/internal/store/api/session"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/graph"
	"github.com/lablup/backend.ai/internal/store/common/history"
)

// recordAudit keeps the audit entries it is given.
type recordAudit struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (r *recordAudit) Record(_ context.Context, _ pgx.Tx, e audit.Entry) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = append(r.entries, e)
	return nil
}

func (r *recordAudit) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.entries)
}

// rowSink keeps the total and the rows of an export.
type rowSink struct {
	total int
	rows  []session.Session
}

func (s *rowSink) Begin(total int) error { s.total = total; return nil }

func (s *rowSink) End() error { return nil }

func (s *rowSink) Write(item session.Session) error {
	s.rows = append(s.rows, item)
	return nil
}

// exportStore is a store of the world that records its audit entries.
func (e *env) exportStore(t *testing.T) (*sessionstore.Store, *recordAudit) {
	t.Helper()
	singletons, err := rbacstore.LoadSingletons(t.Context(), e.Pool)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recordAudit{}
	store, err := sessionstore.New(sessionstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(e.Pool, nil, nil, ""), Gate: rbacstore.NewGate(rbacstore.NewReader(), singletons), Audit: rec, Positions: writepos.New()},
		Graph:    graph.New(),
		History:  history.New(),
		Wakeup:   &waker{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return store, rec
}

func exportInput(limit int, fields ...session.ExportField) session.ExportInput {
	return session.ExportInput{Fields: fields, Limit: limit}
}

// A superadmin exports the sessions the admin search counts, with the columns asked, and the export
// leaves one audit entry.
func TestGlobalExportMatchesTheSearch(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"a", "b", "c"} {
		e.add(t, name)
	}
	store, rec := e.exportStore(t)
	found, err := store.GlobalSearch(e.admin, session.SearchInput{Page: firstPage()})
	if err != nil {
		t.Fatal(err)
	}
	var sink rowSink
	if err := store.GlobalExport(e.admin, exportInput(0, session.ExportName, session.ExportID), &sink); err != nil {
		t.Fatal(err)
	}
	if sink.total != found.Total || len(sink.rows) != found.Total || found.Total != 3 {
		t.Fatalf("export total %d, rows %d, search total %d, want 3 each", sink.total, len(sink.rows), found.Total)
	}
	if got := rec.count(); got != 1 {
		t.Fatalf("audit entries = %d, want 1", got)
	}
}

// A limit cuts the rows and the count the sink was told stays the number of matches.
func TestGlobalExportLimit(t *testing.T) {
	e := newEnv(t)
	for _, name := range []string{"a", "b", "c"} {
		e.add(t, name)
	}
	store, rec := e.exportStore(t)
	var sink rowSink
	if err := store.GlobalExport(e.admin, exportInput(2, session.ExportName), &sink); err != nil {
		t.Fatal(err)
	}
	if sink.total != 3 || len(sink.rows) != 2 {
		t.Fatalf("total %d, rows %d, want 3 and 2", sink.total, len(sink.rows))
	}
	if got := rec.count(); got != 1 {
		t.Fatalf("audit entries = %d, want 1", got)
	}
}

// A user with no global READ of sessions is refused the admin export, and a refusal leaves no entry.
func TestGlobalExportRefusesAUserWithoutTheGlobalRead(t *testing.T) {
	e := newEnv(t)
	e.add(t, "a")
	store, rec := e.exportStore(t)
	var sink rowSink
	err := store.GlobalExport(e.member(t, "project", e.Project), exportInput(0, session.ExportName), &sink)
	wantKind(t, err, errcode.Forbidden)
	if len(sink.rows) != 0 || rec.count() != 0 {
		t.Fatalf("rows %d, entries %d, want none", len(sink.rows), rec.count())
	}
}

// A member of the project exports its sessions; a user with no READ on the project is refused.
func TestScopedExport(t *testing.T) {
	e := newEnv(t)
	e.add(t, "a")
	e.add(t, "b")
	store, rec := e.exportStore(t)
	scope := []session.Scope{session.ProjectScope(entity.NewID[entity.ProjectKind](e.Project))}
	var sink rowSink
	if err := store.ScopedExport(e.member(t, "project", e.Project), scope, exportInput(0, session.ExportName), &sink); err != nil {
		t.Fatal(err)
	}
	if sink.total != 2 || len(sink.rows) != 2 || rec.count() != 1 {
		t.Fatalf("total %d, rows %d, entries %d, want 2, 2 and 1", sink.total, len(sink.rows), rec.count())
	}
	var refused rowSink
	other := session.ProjectScope(entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())))
	err := store.ScopedExport(e.member(t, "project", e.Project), []session.Scope{other}, exportInput(0, session.ExportName), &refused)
	wantKind(t, err, errcode.Forbidden)
	if len(refused.rows) != 0 || rec.count() != 1 {
		t.Fatalf("rows %d, entries %d, want no rows and still 1 entry", len(refused.rows), rec.count())
	}
}
