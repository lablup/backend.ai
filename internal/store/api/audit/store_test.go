package audit_test

import (
	"context"
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
)

func entry(op errcode.Operation, kind audit.ActionKind) audit.Entry {
	return audit.Entry{
		Operation: rbac.Operation{EntityType: "domain", ActionName: "update_domain", CodeOperation: op},
		Kind:      kind,
		ActionID:  uuid.Must(uuid.NewV7()),
		StartedAt: time.Date(2026, 12, 8, 1, 2, 3, 456000000, time.UTC),
		Duration:  1500 * time.Microsecond,
		Requester: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
		ActedAs:   entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
		RequestID: "request-1",
		ClientIP:  netip.MustParseAddr("2001:db8::7"),
		Result:    audit.Succeeded,
	}
}

// asIs stores a client address as it is, as the masker of the API server does with no policy.
type asIs struct{}

func (asIs) Mask(_ context.Context, _ pgx.Tx, addr netip.Addr) (*string, error) {
	return new(addr.String()), nil
}

func record(t *testing.T, pool *pgxpool.Pool, e audit.Entry) error {
	t.Helper()
	rec, err := audit.New(asIs{})
	if err != nil {
		t.Fatal(err)
	}
	return pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return rec.Record(t.Context(), tx, e) })
}

type row struct {
	kind, operation, action, status, description, requestID, clientIP string
	entityType                                                        *string
	entityID                                                          *uuid.UUID
	createdAt                                                         time.Time
	micros                                                            int64
	triggeredBy                                                       string
	actedAs                                                           uuid.UUID
	scopes                                                            []string
}

func rows(t *testing.T, pool *pgxpool.Pool) []row {
	t.Helper()
	r, err := pool.Query(t.Context(), `
		SELECT l.action_kind, l.operation, l.action_name, l.status, l.description, l.request_id, host(l.client_ip),
		       l.entity_type, l.entity_id, l.created_at, (extract(epoch FROM l.duration) * 1000000)::bigint, l.triggered_by, l.acted_as,
		       COALESCE((SELECT array_agg(s.scope_type || ':' || s.scope_id ORDER BY s.scope_type, s.scope_id)
		                 FROM audit_log_scopes s WHERE s.audit_log_id = l.id), '{}')
		FROM audit_logs l ORDER BY l.entity_id NULLS FIRST`)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(r, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.kind, &x.operation, &x.action, &x.status, &x.description, &x.requestID, &x.clientIP,
			&x.entityType, &x.entityID, &x.createdAt, &x.micros, &x.triggeredBy, &x.actedAs, &x.scopes)
		return x, err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRecordWritesTheColumnsOfEveryRow(t *testing.T) {
	pool := dbtest.New(t)
	e := entry(errcode.SoftDelete, audit.KindBulk)
	e.Result = audit.Refused
	e.Description = "domain_soft-delete_forbidden"
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.Targets = []entity.RuntimeID{{Type: "domain", UUID: a}, {Type: "user", UUID: b}}
	if err := record(t, pool, e); err != nil {
		t.Fatal(err)
	}
	got := rows(t, pool)
	if len(got) != 2 {
		t.Fatalf("rows = %d, want 2", len(got))
	}
	types := map[uuid.UUID]string{a: "domain", b: "user"}
	for _, r := range got {
		if r.entityID == nil || r.entityType == nil || types[*r.entityID] != *r.entityType {
			t.Fatalf("row entity = %v %v", r.entityType, r.entityID)
		}
		if r.kind != "bulk" || r.operation != "delete" || r.action != "update_domain" || r.status != "denied" ||
			r.description != e.Description || r.requestID != "request-1" || r.clientIP != "2001:db8::7" ||
			!r.createdAt.Equal(e.StartedAt) || r.micros != 1500 || r.triggeredBy != e.Requester.String() || r.actedAs != e.ActedAs.UUID() || len(r.scopes) != 0 {
			t.Fatalf("row = %+v", r)
		}
	}
}

func TestRecordNoTargetIsOneRowOfTheEntityType(t *testing.T) {
	pool := dbtest.New(t)
	e := entry(errcode.Create, audit.KindGlobal)
	if err := record(t, pool, e); err != nil {
		t.Fatal(err)
	}
	got := rows(t, pool)
	if len(got) != 1 || got[0].entityID != nil || got[0].entityType == nil || *got[0].entityType != "domain" || got[0].kind != "global" {
		t.Fatalf("rows = %+v", got)
	}
}

func TestRecordRelationNamesNoType(t *testing.T) {
	pool := dbtest.New(t)
	e := entry(errcode.Create, audit.KindRelation)
	from, to := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	e.Scopes = []entity.RuntimeID{{Type: "domain", UUID: from}, {Type: "user", UUID: to}, {Type: "domain", UUID: from}}
	if err := record(t, pool, e); err != nil {
		t.Fatal(err)
	}
	got := rows(t, pool)
	if len(got) != 1 || got[0].entityID != nil || got[0].entityType != nil {
		t.Fatalf("rows = %+v", got)
	}
	want := []string{"domain:" + from.String(), "user:" + to.String()}
	if len(got[0].scopes) != 2 || got[0].scopes[0] != want[0] || got[0].scopes[1] != want[1] {
		t.Fatalf("scopes = %v, want %v", got[0].scopes, want)
	}
}

func TestRecordEveryRowNamesEveryScope(t *testing.T) {
	pool := dbtest.New(t)
	e := entry(errcode.Update, audit.KindScope)
	scope := uuid.Must(uuid.NewV7())
	e.Scopes = []entity.RuntimeID{{Type: "domain", UUID: scope}}
	e.Targets = []entity.RuntimeID{{Type: "user", UUID: uuid.Must(uuid.NewV7())}, {Type: "user", UUID: uuid.Must(uuid.NewV7())}}
	if err := record(t, pool, e); err != nil {
		t.Fatal(err)
	}
	got := rows(t, pool)
	if len(got) != 2 {
		t.Fatalf("rows = %d", len(got))
	}
	for _, r := range got {
		if len(r.scopes) != 1 || r.scopes[0] != "domain:"+scope.String() {
			t.Fatalf("scopes = %v", r.scopes)
		}
	}
}

func TestRecordMapsTheOperationAndTheResult(t *testing.T) {
	cases := []struct {
		op        errcode.Operation
		operation string
	}{
		{errcode.Create, "create"},
		{errcode.Read, "get"},
		{errcode.Search, "search"},
		{errcode.Update, "update"},
		{errcode.SoftDelete, "delete"},
		{errcode.Restore, "restore"},
		{errcode.Purge, "purge"},
	}
	for _, c := range cases {
		t.Run(string(c.op), func(t *testing.T) {
			pool := dbtest.New(t)
			if err := record(t, pool, entry(c.op, audit.KindSingleEntity)); err != nil {
				t.Fatal(err)
			}
			if got := rows(t, pool); len(got) != 1 || got[0].operation != c.operation {
				t.Fatalf("rows = %+v, want the operation %s", got, c.operation)
			}
		})
	}
	results := map[audit.Result]string{audit.Succeeded: "success", audit.Refused: "denied", audit.Failed: "error"}
	for result, status := range results {
		t.Run(status, func(t *testing.T) {
			pool := dbtest.New(t)
			e := entry(errcode.Update, audit.KindSingleEntity)
			e.Result = result
			if err := record(t, pool, e); err != nil {
				t.Fatal(err)
			}
			if got := rows(t, pool); len(got) != 1 || got[0].status != status {
				t.Fatalf("rows = %+v, want the status %s", got, status)
			}
		})
	}
}

func TestRecordRejectsAnIncompleteEntry(t *testing.T) {
	cases := map[string]func(*audit.Entry){
		"no kind":           func(e *audit.Entry) { e.Kind = "" },
		"no action id":      func(e *audit.Entry) { e.ActionID = uuid.Nil },
		"no requester":      func(e *audit.Entry) { e.Requester = entity.UserID{} },
		"no acting user":    func(e *audit.Entry) { e.ActedAs = entity.UserID{} },
		"no request id":     func(e *audit.Entry) { e.RequestID = "" },
		"no client address": func(e *audit.Entry) { e.ClientIP = netip.Addr{} },
		"unknown operation": func(e *audit.Entry) { e.Operation.CodeOperation = "upsert" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			pool := dbtest.New(t)
			e := entry(errcode.Update, audit.KindSingleEntity)
			mutate(&e)
			if err := record(t, pool, e); err == nil {
				t.Fatal("the entry was recorded")
			}
			if got := rows(t, pool); len(got) != 0 {
				t.Fatalf("rows = %+v", got)
			}
		})
	}
}

// Without a Masker there is no Store, so no record stores an address as it is.
func TestNewRejectsNoMasker(t *testing.T) {
	if s, err := audit.New(nil); err == nil || s != nil {
		t.Fatalf("New(nil) = %v, %v, want an error", s, err)
	}
}
