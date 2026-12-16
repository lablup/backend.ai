package auditlogstore

import (
	"context"
	"net/netip"
	"time"

	"github.com/lablup/backend.ai/internal/domain/clientipmasking"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// GlobalSearch reads one page of the records of every target by offset, with the total, newest
// first (created_at, then id, descending). The gate is the global READ of the records. A record
// created within the settle window is read as well: an offset page is not a position in a stream.
func (s *Store) GlobalSearch(ctx context.Context, in auditlog.SearchInput) (query.Result[auditlog.Record], error) {
	return pipeline.Read(ctx, s.env, offsetRead{s: s, in: in})
}

// ScopedSearch reads one page of the records of the target by offset, with the total. The gate
// is the READ of the target, which the global READ of the records passes as well.
func (s *Store) ScopedSearch(ctx context.Context, scopes []auditlog.Target, in auditlog.SearchInput) (query.Result[auditlog.Record], error) {
	target, err := auditlog.ScopedTarget(scopes)
	if err != nil {
		return query.Result[auditlog.Record]{}, err
	}
	return pipeline.Read(ctx, s.env, offsetRead{s: s, in: in, target: &target})
}

// GlobalCursorSearch reads the records of every target after a cursor, newest first. The gate is
// the global READ of the records. A record within the settle window is left out.
func (s *Store) GlobalCursorSearch(ctx context.Context, in auditlog.CursorSearchInput) (auditlog.CursorPage, error) {
	return pipeline.Read(ctx, s.env, cursorRead{s: s, in: in})
}

// ScopedCursorSearch reads the records of the target after a cursor, newest first. The gate is
// that of ScopedSearch.
func (s *Store) ScopedCursorSearch(ctx context.Context, scopes []auditlog.Target, in auditlog.CursorSearchInput) (auditlog.CursorPage, error) {
	target, err := auditlog.ScopedTarget(scopes)
	if err != nil {
		return auditlog.CursorPage{}, err
	}
	return pipeline.Read(ctx, s.env, cursorRead{s: s, in: in, target: &target})
}

// offsetRead is the read of GlobalSearch, and of ScopedSearch when the target is set.
type offsetRead struct {
	s      *Store
	in     auditlog.SearchInput
	target *auditlog.Target
}

func (r offsetRead) Requirement() rbac.Requirement { return requirementOf(r.target) }

func (offsetRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (r offsetRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (query.Result[auditlog.Record], error) {
	res, err := r.s.searcher.Global(ctx, tx, search.Query{
		Where: search.And(targetCond(r.target), filterCond(r.in.Filter)), Page: r.in.Page, Columns: searchColumns(), Skip: r.in.Skip,
	})
	if err != nil {
		return res, err
	}
	if err := r.s.attachScopes(ctx, tx, res.Items); err != nil {
		return res, err
	}
	return res, r.s.maskAddresses(ctx, tx, res.Items)
}

// cursorRead is the read of GlobalCursorSearch, and of ScopedCursorSearch when the target is set.
type cursorRead struct {
	s      *Store
	in     auditlog.CursorSearchInput
	target *auditlog.Target
}

func (r cursorRead) Requirement() rbac.Requirement { return requirementOf(r.target) }

func (cursorRead) ReadTarget() db.ReadTarget { return db.ReadStandbyPermissionOnly }

func (r cursorRead) Read(ctx context.Context, tx pgx.Tx, _ pipeline.Granted) (auditlog.CursorPage, error) {
	in := r.in
	q := search.CursorQuery{
		Where:   search.And(targetCond(r.target), filterCond(in.Filter)),
		Limit:   in.Limit,
		Columns: searchColumns(),
		Skip:    in.Skip,
	}
	if in.After != nil {
		c, err := r.s.spec.ParseCursor(*in.After)
		if err != nil {
			return auditlog.CursorPage{}, err
		}
		q.After = &c
	}
	res, err := r.s.searcher.GlobalCursor(ctx, tx, q)
	if err != nil {
		return auditlog.CursorPage{}, err
	}
	if err := r.s.attachScopes(ctx, tx, res.Items); err != nil {
		return auditlog.CursorPage{}, err
	}
	if err := r.s.maskAddresses(ctx, tx, res.Items); err != nil {
		return auditlog.CursorPage{}, err
	}
	page := auditlog.CursorPage{Items: make([]auditlog.Item, len(res.Cursors)), HasNext: res.HasNext}
	for i, c := range res.Cursors {
		page.Items[i].Cursor = c.String()
		if i < len(res.Items) {
			page.Items[i].Record = res.Items[i]
		}
	}
	return page, nil
}

// requirementOf is the global READ of the records, or for a target the READ of the target,
// which the global READ of the records passes as well, so the records of a purged target are
// read through it.
func requirementOf(target *auditlog.Target) rbac.Requirement {
	if target == nil {
		return rbac.GlobalRequirement{Op: auditlog.SearchOperation()}
	}
	id := target.Runtime()
	return rbac.FieldRequirement{
		Owners: []rbac.SingleRequirement{{Op: auditlog.ScopedSearchOperation(id.Type), ID: id}},
		Global: auditlog.SearchOperation(),
	}
}

// targetCond matches the records of the target: those that name the entity or have it as a
// scope, or those the user requested. No target is no condition.
func targetCond(t *auditlog.Target) search.Cond {
	switch {
	case t == nil:
		return search.Cond{}
	case t.User != nil:
		return search.Eq(schema.AuditLogsTriggeredBy, t.User.UUID())
	}
	e := *t.Entity
	return search.Or(
		search.And(search.Eq(schema.AuditLogsEntityType, string(e.Type)), search.Eq(schema.AuditLogsEntityID, e.UUID)),
		search.Exists(schema.AuditLogScopesAuditLogID, search.And(
			search.Eq(schema.AuditLogScopesScopeType, string(e.Type)), search.Eq(schema.AuditLogScopesScopeID, e.UUID),
		)),
	)
}

// maskAddresses applies the client IP masking policy of the audit logs, else the default one,
// to the address of each record: a record the policy drops has none. The policy is read in
// the transaction of the read, so a change of the policy applies to the records already stored.
func (s *Store) maskAddresses(ctx context.Context, conn pgx.Tx, records []auditlog.Record) error {
	if len(records) == 0 {
		return nil
	}
	rows, err := s.q.ListAuditLogMaskingPolicies(ctx, conn)
	if err != nil {
		return db.TranslateSearchError(err, auditlog.Type())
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
	policy := clientipmasking.Resolve(policies, clientipmasking.TargetAuditLogs)
	if policy == nil {
		return nil
	}
	for i := range records {
		if records[i].ClientIP == nil {
			continue
		}
		addr, err := netip.ParseAddr(*records[i].ClientIP)
		if err != nil {
			records[i].ClientIP = nil
			continue
		}
		masked, ok := clientipmasking.Mask(policy, addr)
		if !ok {
			records[i].ClientIP = nil
			continue
		}
		v := masked.String()
		records[i].ClientIP = &v
	}
	return nil
}

// attachScopes sets the scopes of the records, at most auditlog.MaxScopes each, in one statement.
func (s *Store) attachScopes(ctx context.Context, conn pgx.Tx, records []auditlog.Record) error {
	if len(records) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(records))
	at := make(map[uuid.UUID]int, len(records))
	for i, r := range records {
		ids[i] = r.ID.UUID()
		at[ids[i]] = i
		records[i].Scopes = []auditlog.Scope{}
	}
	rows, err := s.q.ListAuditLogScopes(ctx, conn, ids)
	if err != nil {
		return db.TranslateSearchError(err, auditlog.Type())
	}
	for _, row := range rows {
		i := at[row.AuditLogID]
		if len(records[i].Scopes) < auditlog.MaxScopes {
			records[i].Scopes = append(records[i].Scopes, auditlog.Scope{Type: entity.Type(row.ScopeType), ID: row.ScopeID})
		}
	}
	return nil
}

// searchColumns are the columns recordScanner reads, in order.
func searchColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.AuditLogsID, schema.AuditLogsActionID, schema.AuditLogsActionKind, schema.AuditLogsActionName,
		schema.AuditLogsOperation, schema.AuditLogsEntityType, schema.AuditLogsEntityID, schema.AuditLogsStatus,
		schema.AuditLogsDescription, schema.AuditLogsTriggeredBy, schema.AuditLogsActedAs, schema.AuditLogsRequestID,
		schema.AuditLogsClientIP, schema.AuditLogsDuration, schema.AuditLogsCreatedAt,
	}
}

// recordScanner reads a row of audit_logs.
type recordScanner struct{}

func (recordScanner) Scan(r search.Row) (auditlog.Record, error) {
	var (
		rec                       auditlog.Record
		id                        uuid.UUID
		kind, entityType, request *string
		operation, status         string
		clientIP                  *netip.Addr
		duration                  pgtype.Interval
		created                   time.Time
	)
	err := r.Scan(&id, &rec.ActionID, &kind, &rec.ActionName, &operation, &entityType, &rec.EntityID, &status,
		&rec.Description, &rec.TriggeredBy, &rec.ActedAs, &request, &clientIP, &duration, &created)
	if err != nil {
		return auditlog.Record{}, err
	}
	rec.ID = entity.NewFieldID[entity.AuditLogKind](id)
	if kind != nil {
		k := auditlog.ActionKind(*kind)
		rec.ActionKind = &k
	}
	rec.Operation, rec.Status = auditlog.Operation(operation), auditlog.Status(status)
	rec.EntityType, rec.RequestID = entityType, request
	if clientIP != nil {
		s := clientIP.String()
		rec.ClientIP = &s
	}
	if duration.Valid {
		d := time.Duration(duration.Microseconds) * time.Microsecond
		rec.Duration = &d
	}
	rec.CreatedAt = created
	return rec, nil
}

// filterCond turns a filter into a condition: the conditions that are set apply together.
func filterCond(f auditlog.Filter) search.Cond {
	var cs []search.Cond
	if f.EntityType != nil {
		cs = append(cs, search.MatchNullable(schema.AuditLogsEntityType, *f.EntityType))
	}
	if f.EntityID != nil {
		cs = append(cs, uuidCond(schema.AuditLogsEntityID, *f.EntityID, nullable))
	}
	if f.ActionID != nil {
		cs = append(cs, uuidCond(schema.AuditLogsActionID, *f.ActionID, notNull))
	}
	if f.ActionKind != nil {
		cs = append(cs, enumCond(schema.AuditLogsActionKind, f.ActionKind, nullable))
	}
	if f.ActionName != nil {
		cs = append(cs, search.Match(schema.AuditLogsActionName, *f.ActionName))
	}
	if f.Operation != nil {
		cs = append(cs, enumCond(schema.AuditLogsOperation, f.Operation, notNull))
	}
	if f.Status != nil {
		cs = append(cs, enumCond(schema.AuditLogsStatus, f.Status, notNull))
	}
	if f.TriggeredBy != nil {
		cs = append(cs, uuidCond(schema.AuditLogsTriggeredBy, *f.TriggeredBy, nullable))
	}
	if f.ActedAs != nil {
		cs = append(cs, uuidCond(schema.AuditLogsActedAs, *f.ActedAs, nullable))
	}
	if f.RequestID != nil {
		cs = append(cs, search.MatchNullable(schema.AuditLogsRequestID, *f.RequestID))
	}
	if f.CreatedAt != nil {
		cs = append(cs, search.Time(schema.AuditLogsCreatedAt, *f.CreatedAt))
	}
	if f.And != nil {
		cs = append(cs, search.And(filterConds(f.And)...))
	}
	if f.Or != nil {
		cs = append(cs, search.Or(filterConds(f.Or)...))
	}
	if f.Not != nil {
		cs = append(cs, search.Not(search.Or(filterConds(f.Not)...)))
	}
	return search.And(cs...)
}

func filterConds(fs []auditlog.Filter) []search.Cond {
	out := make([]search.Cond, len(fs))
	for i, f := range fs {
		out[i] = filterCond(f)
	}
	return out
}

func anyOf[T comparable](col schema.Col[T], vs []T) search.Cond {
	cs := make([]search.Cond, len(vs))
	for i, v := range vs {
		cs[i] = search.Eq(col, v)
	}
	return search.Or(cs...)
}

// columnNull tells whether a column may be NULL: a not condition on it matches the NULL rows.
type columnNull bool

const (
	notNull  columnNull = false
	nullable columnNull = true
)

// not is the condition where does not hold on col: the NULL rows of a nullable column match.
func (n columnNull) not(col schema.Col[uuid.UUID], where search.Cond) search.Cond {
	if n == nullable {
		return search.NotOrNull(col, where)
	}
	return search.Not(where)
}

// enumCond turns an enum filter on a string column into a condition. A filter with no operator
// is rejected, as an empty string filter is.
func enumCond[T ~string](col schema.Col[string], f *query.EnumFilter[T], null columnNull) search.Cond {
	strs := func(vs []T) []string {
		out := make([]string, len(vs))
		for i, v := range vs {
			out[i] = string(v)
		}
		return out
	}
	not := func(where search.Cond) search.Cond {
		if null == nullable {
			return search.NotOrNull(col, where)
		}
		return search.Not(where)
	}
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, string(*f.Equals)))
	}
	if f.NotEquals != nil {
		cs = append(cs, not(search.Eq(col, string(*f.NotEquals))))
	}
	if f.In != nil {
		cs = append(cs, anyOf(col, strs(f.In)))
	}
	if f.NotIn != nil {
		cs = append(cs, not(anyOf(col, strs(f.NotIn))))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}

// uuidCond turns a UUID filter on a uuid column into a condition. A not operator on a nullable
// column matches the rows whose column is NULL.
func uuidCond(col schema.Col[uuid.UUID], f query.UUIDFilter, null columnNull) search.Cond {
	var cs []search.Cond
	if f.Equals != nil {
		cs = append(cs, search.Eq(col, *f.Equals))
	}
	if f.NotEquals != nil {
		cs = append(cs, null.not(col, search.Eq(col, *f.NotEquals)))
	}
	if f.In != nil {
		cs = append(cs, anyOf(col, f.In))
	}
	if f.NotIn != nil {
		cs = append(cs, null.not(col, anyOf(col, f.NotIn)))
	}
	if len(cs) == 0 {
		return search.Or()
	}
	return search.And(cs...)
}
