package clientipmaskingstore_test

import (
	"net/netip"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
)

// A record stores the address the client IP masking policy of the audit logs, else the default
// policy, makes of it, and a drop policy stores none.
func TestRecordMasksTheClientAddress(t *testing.T) {
	pool := dbtest.New(t)
	addressOf := func() *string {
		var v *string
		if err := pool.QueryRow(t.Context(), `SELECT host(client_ip) FROM audit_logs ORDER BY created_at DESC, id LIMIT 1`).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	recorder := clientipmaskingstoretest.Recorder(t)
	var writes time.Duration
	write := func(addr string) {
		writes++
		e := audit.Entry{
			Operation: rbac.Operation{EntityType: "domain", ActionName: "update_domain", CodeOperation: errcode.Create},
			Kind:      audit.KindGlobal,
			ActionID:  uuid.Must(uuid.NewV7()),
			StartedAt: time.Date(2026, 12, 8, 1, 2, 3, 456000000, time.UTC).Add(writes * time.Second),
			Duration:  1500 * time.Microsecond,
			Requester: entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
			ActedAs:   entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7())),
			RequestID: "request-1",
			ClientIP:  netip.MustParseAddr(addr),
			Result:    audit.Succeeded,
		}
		if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error { return recorder.Record(t.Context(), tx, e) }); err != nil {
			t.Fatal(err)
		}
	}
	write("203.0.113.77")
	if got := addressOf(); got == nil || *got != "203.0.113.77" {
		t.Fatalf("without a policy = %v, want the address", got)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO client_ip_masking_policies (target_type, mode) VALUES ('default', 'truncate')`); err != nil {
		t.Fatal(err)
	}
	write("203.0.113.77")
	if got := addressOf(); got == nil || *got != "203.0.113.0" {
		t.Fatalf("default truncate = %v, want 203.0.113.0", got)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO client_ip_masking_policies (target_type, mode, ipv6_prefix) VALUES ('audit_logs', 'truncate', 32)`); err != nil {
		t.Fatal(err)
	}
	write("2001:db8:1:2:3:4:5:6")
	if got := addressOf(); got == nil || *got != "2001:db8::" {
		t.Fatalf("audit_logs truncate = %v, want 2001:db8::", got)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE client_ip_masking_policies SET mode = 'drop' WHERE target_type = 'audit_logs'`); err != nil {
		t.Fatal(err)
	}
	write("203.0.113.77")
	if got := addressOf(); got != nil {
		t.Fatalf("audit_logs drop = %v, want none", *got)
	}
}
