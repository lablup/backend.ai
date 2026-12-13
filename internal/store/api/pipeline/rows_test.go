package pipeline_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// logRow is a row of audit_logs with its scopes, as "type:id".
type logRow struct {
	Kind        string
	EntityType  *string
	EntityID    *uuid.UUID
	Operation   string
	ActionName  string
	Status      string
	ActionID    uuid.UUID
	Description string
	RequestID   string
	ClientIP    string
	ActedAs     uuid.UUID
	TriggeredBy string
	Scopes      []string
}

// logs returns the rows of audit_logs, ordered by entity id so a test can compare them.
func (h *harness) logs(t *testing.T) []logRow {
	t.Helper()
	rows, err := h.pool.Query(t.Context(), `
		SELECT l.action_kind, l.entity_type, l.entity_id, l.operation, l.action_name, l.status, l.action_id,
		       l.description, l.request_id, host(l.client_ip), l.acted_as, l.triggered_by,
		       COALESCE((SELECT array_agg(s.scope_type || ':' || s.scope_id ORDER BY s.scope_type, s.scope_id)
		                 FROM audit_log_scopes s WHERE s.audit_log_id = l.id), '{}')
		FROM audit_logs l ORDER BY l.entity_id NULLS FIRST, l.id`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (logRow, error) {
		var l logRow
		err := r.Scan(&l.Kind, &l.EntityType, &l.EntityID, &l.Operation, &l.ActionName, &l.Status, &l.ActionID,
			&l.Description, &l.RequestID, &l.ClientIP, &l.ActedAs, &l.TriggeredBy, &l.Scopes)
		return l, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func wantLogCount(t *testing.T, h *harness, want int) []logRow {
	t.Helper()
	rows := h.logs(t)
	if len(rows) != want {
		t.Fatalf("audit_logs has %d rows, want %d: %+v", len(rows), want, rows)
	}
	return rows
}

// wantRow checks the columns every row of a run has, and the ones the case names.
func wantRow(t *testing.T, l logRow, kind, status string) {
	t.Helper()
	if l.Kind != kind || l.Status != status {
		t.Fatalf("row kind/status = %s/%s, want %s/%s: %+v", l.Kind, l.Status, kind, status, l)
	}
	if l.Operation != "update" || l.ActionName != "update_domain" {
		t.Fatalf("row operation = %s, action = %s, want update, update_domain", l.Operation, l.ActionName)
	}
	if l.RequestID != testRequestID || l.ClientIP != testClientIP {
		t.Fatalf("row request id = %q, client ip = %q", l.RequestID, l.ClientIP)
	}
	if l.ActedAs == uuid.Nil || l.TriggeredBy != l.ActedAs.String() {
		t.Fatalf("row actor = %s, triggered by = %q", l.ActedAs, l.TriggeredBy)
	}
}

func wantEntity(t *testing.T, l logRow, typ string, id uuid.UUID) {
	t.Helper()
	if l.EntityType == nil || *l.EntityType != typ || l.EntityID == nil || *l.EntityID != id {
		t.Fatalf("row entity = %v %v, want %s %s", l.EntityType, l.EntityID, typ, id)
	}
}

func wantNoEntity(t *testing.T, l logRow, typ string) {
	t.Helper()
	if l.EntityID != nil {
		t.Fatalf("row names the entity %v, want none", l.EntityID)
	}
	switch {
	case typ == "" && l.EntityType != nil:
		t.Fatalf("row names the entity type %s, want none", *l.EntityType)
	case typ != "" && (l.EntityType == nil || *l.EntityType != typ):
		t.Fatalf("row entity type = %v, want %s", l.EntityType, typ)
	}
}

func wantScopeRows(t *testing.T, l logRow, want ...string) {
	t.Helper()
	slices.Sort(want)
	if !slices.Equal(l.Scopes, want) {
		t.Fatalf("row scopes = %v, want %v", l.Scopes, want)
	}
}

func scopeText(typ string, id uuid.UUID) string { return typ + ":" + id.String() }

func wantDescription(t *testing.T, l logRow, want string) {
	t.Helper()
	if !strings.HasPrefix(l.Description, want) {
		t.Fatalf("row description = %q, want it to start with %q", l.Description, want)
	}
}
