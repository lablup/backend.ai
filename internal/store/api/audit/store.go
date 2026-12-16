package audit

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/audit/internal/sqlgen"
)

// Store writes the records into audit_logs and audit_log_scopes. Build it once with New
// and share it.
type Store struct {
	q *sqlgen.Queries
}

// New returns a Store.
func New() *Store { return &Store{q: sqlgen.New()} }

// Record writes the records of the entry in the transaction: a record for each target,
// or one record with no entity when the entry has none, and a scope row of each scope for
// every record. A record with no entity names the entity type of the operation, except a
// relation, which names none. The entry needs a kind, an action id, an actor, a request
// id and a client address.
func (s *Store) Record(ctx context.Context, tx pgx.Tx, e Entry) error {
	if err := check(e); err != nil {
		return err
	}
	operation, err := operationName(e.Operation.CodeOperation)
	if err != nil {
		return err
	}
	masked, err := s.maskedClientIP(ctx, tx, e.ClientIP)
	if err != nil {
		return err
	}
	c := common{
		kind:        string(e.Kind),
		operation:   operation,
		action:      e.Operation.ActionName,
		startedAt:   pgtype.Timestamptz{Time: e.StartedAt, Valid: true},
		actionID:    e.ActionID,
		requestID:   e.RequestID,
		requester:   e.Requester.UUID(),
		actedAs:     e.ActedAs.UUID(),
		description: e.Description,
		micros:      e.Duration.Microseconds(),
		clientIP:    clientText(masked),
		status:      statusName(e.Result),
	}
	ids, err := s.insert(ctx, tx, e, c)
	if err != nil {
		return fmt.Errorf("record the audit entry of %s: %w", e.Operation.ActionName, err)
	}
	scopes := uniqueScopes(e.Scopes)
	if len(scopes) == 0 {
		return nil
	}
	arg := sqlgen.InsertAuditLogScopesParams{LogIds: ids}
	for _, scope := range scopes {
		arg.ScopeTypes = append(arg.ScopeTypes, string(scope.Type))
		arg.ScopeIds = append(arg.ScopeIds, scope.UUID)
	}
	if err := s.q.InsertAuditLogScopes(ctx, tx, arg); err != nil {
		return fmt.Errorf("record the audit scopes of %s: %w", e.Operation.ActionName, err)
	}
	return nil
}

// maskedClientIP returns the address to store: the one the client IP masking policy of the
// audit logs, else the default one, makes of addr. The policy is read in the transaction, so the
// record is masked by the policy of its commit. Nil when the policy drops the address.
func (s *Store) maskedClientIP(ctx context.Context, tx pgx.Tx, addr netip.Addr) (*string, error) {
	rows, err := s.q.ListAuditMaskingPolicies(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("read the client IP masking policies: %w", err)
	}
	policies := make([]clientipmasking.Policy, len(rows))
	for i, r := range rows {
		policies[i] = clientipmasking.Policy{TargetType: clientipmasking.Target(r.TargetType), Mode: clientipmasking.Mode(r.Mode)}
		if r.Ipv4Prefix.Valid {
			n := int(r.Ipv4Prefix.Int16)
			policies[i].IPv4Prefix = &n
		}
		if r.Ipv6Prefix.Valid {
			n := int(r.Ipv6Prefix.Int16)
			policies[i].IPv6Prefix = &n
		}
	}
	return clientipmasking.MaskWrite(policies, clientipmasking.TargetAuditLogs, addr), nil
}

func clientText(v *string) pgtype.Text {
	if v == nil {
		return pgtype.Text{}
	}
	return pgtype.Text{String: *v, Valid: true}
}

// common holds the columns every record of an entry shares.
type common struct {
	kind        string
	operation   string
	action      string
	startedAt   pgtype.Timestamptz
	actionID    uuid.UUID
	requestID   string
	requester   uuid.UUID
	actedAs     uuid.UUID
	description string
	micros      int64
	clientIP    pgtype.Text
	status      string
}

func (s *Store) insert(ctx context.Context, tx pgx.Tx, e Entry, c common) ([]uuid.UUID, error) {
	if len(e.Targets) == 0 {
		id, err := s.q.InsertUntargetedAuditLog(ctx, tx, sqlgen.InsertUntargetedAuditLogParams{
			ActionKind:     c.kind,
			EntityType:     untargetedType(e),
			Operation:      c.operation,
			ActionName:     c.action,
			CreatedAt:      c.startedAt,
			ActionID:       c.actionID,
			RequestID:      c.requestID,
			TriggeredBy:    c.requester,
			ActedAs:        c.actedAs,
			Description:    c.description,
			DurationMicros: c.micros,
			ClientIp:       c.clientIP,
			Status:         c.status,
		})
		return []uuid.UUID{id}, err
	}
	arg := sqlgen.InsertAuditLogsParams{
		ActionKind:     c.kind,
		Operation:      c.operation,
		ActionName:     c.action,
		CreatedAt:      c.startedAt,
		ActionID:       c.actionID,
		RequestID:      c.requestID,
		TriggeredBy:    c.requester,
		ActedAs:        c.actedAs,
		Description:    c.description,
		DurationMicros: c.micros,
		ClientIp:       c.clientIP,
		Status:         c.status,
	}
	for _, t := range e.Targets {
		arg.EntityTypes = append(arg.EntityTypes, string(t.Type))
		arg.EntityIds = append(arg.EntityIds, t.UUID)
	}
	return s.q.InsertAuditLogs(ctx, tx, arg)
}

func check(e Entry) error {
	switch {
	case e.Kind == "":
		return errors.New("the audit entry has no action kind")
	case e.ActionID == uuid.Nil:
		return errors.New("the audit entry has no action id")
	case e.Requester.IsZero() || e.ActedAs.IsZero():
		return errors.New("the audit entry has no requester or acting user")
	case e.RequestID == "":
		return errors.New("the audit entry has no request id")
	case !e.ClientIP.IsValid():
		return errors.New("the audit entry has no client address")
	}
	return nil
}

// untargetedType is the entity_type of a record with no entity. A relation stands between
// two entities and is neither of them, so it names no type.
func untargetedType(e Entry) pgtype.Text {
	if e.Kind == KindRelation {
		return pgtype.Text{}
	}
	return pgtype.Text{String: string(e.Operation.EntityType), Valid: true}
}

// operationName is the audit_logs.operation value of an operation: the name of the
// ActionOperationType of the Python manager, so one value finds the records of both.
func operationName(op errcode.Operation) (string, error) {
	switch op {
	case errcode.Create:
		return "create", nil
	case errcode.Read:
		return "get", nil
	case errcode.Search:
		return "search", nil
	case errcode.Update:
		return "update", nil
	case errcode.SoftDelete:
		return "delete", nil
	case errcode.Restore:
		return "restore", nil
	case errcode.Purge:
		return "purge", nil
	}
	return "", fmt.Errorf("the operation %q has no audit operation name", op)
}

// statusName is the audit_logs.status value: the OperationStatus of the Python manager.
func statusName(r Result) string {
	switch r {
	case Succeeded:
		return "success"
	case Refused:
		return "denied"
	case Failed:
		return "error"
	}
	return "unknown"
}

func uniqueScopes(scopes []entity.RuntimeID) []entity.RuntimeID {
	var out []entity.RuntimeID
	for _, s := range scopes {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}
