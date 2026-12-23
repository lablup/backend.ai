package idlecheckerstore

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/idlechecker/internal/sqlgen"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

// scopeKey is a scope of a partitioned search of the bindings: the id of a scope of one type.
type scopeKey struct {
	typ entity.Type
	id  uuid.UUID
}

func (k scopeKey) UUID() uuid.UUID { return k.id }

func (k scopeKey) Runtime() entity.RuntimeID { return entity.RuntimeID{Type: k.typ, UUID: k.id} }

// ListUnderScopes reads one page of the bindings under each scope of in.Scopes, all of one
// type, in one statement: the filter, the order, the page and the skip apply to each scope on
// its own. The gate is the READ of the idle checker type in each scope; a scope in which the
// acting user may not read has an empty list, not an error. It reads from the standby when the
// standby replayed the write positions of the request and records no audit entry.
func (s *Store) ListUnderScopes(ctx context.Context, in idlechecker.ScopeListInput) ([]idlechecker.ScopeList, error) {
	return pipeline.ReadScopeEach(ctx, s.std.Pipeline, scopeListRead{s: s, in: in})
}

type scopeListRead struct {
	s  *Store
	in idlechecker.ScopeListInput
}

func (scopeListRead) Requirement() rbac.ScopeEachRequirement {
	return rbac.ScopeEachRequirement{Op: idlechecker.ScopeListOperation()}
}

func (scopeListRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r scopeListRead) Parents() []scopeKey {
	out := make([]scopeKey, len(r.in.Scopes))
	for i, id := range r.in.Scopes {
		out[i] = scopeKey{typ: r.in.ScopeType.EntityType(), id: id}
	}
	return out
}

func (r scopeListRead) Empty(parent scopeKey) idlechecker.ScopeList {
	return idlechecker.ScopeList{ScopeID: parent.id, Page: query.Result[idlechecker.Binding]{Items: []idlechecker.Binding{}}}
}

func (r scopeListRead) Read(ctx context.Context, tx pgx.Tx, g pipeline.Granted) ([]idlechecker.ScopeList, error) {
	in := r.in
	order := make([]search.OrderBy, 0, len(in.Order)+1)
	for _, o := range in.Order {
		ref, ok := r.s.bindingOrders[o.Field]
		if !ok {
			return nil, errcode.NewEntity(idlechecker.Type(), errcode.Search, errcode.InvalidInput).WithMsg(fmt.Sprintf("ordering by %s is not supported", o.Field))
		}
		order = append(order, search.OrderBy{Ref: ref, Direction: o.Direction})
	}
	if len(order) == 0 {
		order = append(order, search.OrderBy{Ref: search.Col(schema.IdleCheckerBindingsIdleCheckerID), Direction: query.Asc})
	}
	parents := make([]scopeKey, len(g.Scopes))
	for i, sc := range g.Scopes {
		parents[i] = scopeKey{typ: sc.Type, id: sc.UUID}
	}
	pages, err := search.Partitioned(ctx, r.s.bindingSearcher, tx, search.Partition[idlechecker.Binding, scopeKey]{
		Parents: parents,
		Column:  schema.Col[scopeKey](schema.IdleCheckerBindingsScopeID),
		Query: search.Query{
			Where: search.And(
				search.Eq(schema.IdleCheckerBindingsScopeType, string(in.ScopeType)),
				r.s.bindingFilters.Cond(in.Filter),
			),
			Order:   order,
			Page:    in.Page,
			Columns: bindingColumns(),
			Skip:    in.Skip,
		},
		ParentKey: bindingScope{typ: in.ScopeType.EntityType()},
	})
	if err != nil {
		return nil, err
	}
	out := make([]idlechecker.ScopeList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[idlechecker.Binding]{Items: []idlechecker.Binding{}}
		}
		out[i] = idlechecker.ScopeList{ScopeID: p.id, Page: page}
	}
	return out, nil
}

// bindingScope names the scope of a binding row of a partitioned search.
type bindingScope struct{ typ entity.Type }

func (b bindingScope) ParentOf(v idlechecker.Binding) scopeKey {
	return scopeKey{typ: b.typ, id: v.ScopeID}
}

// newBindingFilters declares the filter of the bindings.
func newBindingFilters() search.FilterSpec[idlechecker.BindingFilter] {
	type F = idlechecker.BindingFilter
	return search.FilterSpec[F]{
		Fields: []search.Field[F]{
			func(f F) search.Cond {
				if f.Enabled == nil {
					return search.Cond{}
				}
				return search.Eq(schema.IdleCheckerBindingsEnabled, *f.Enabled)
			},
			search.TimeField(schema.IdleCheckerBindingsCreatedAt, func(f F) *query.TimeFilter { return f.CreatedAt }),
			search.TimeField(schema.IdleCheckerBindingsUpdatedAt, func(f F) *query.TimeFilter { return f.UpdatedAt }),
		},
	}
}

func bindingColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.IdleCheckerBindingsIdleCheckerID, schema.IdleCheckerBindingsScopeType, schema.IdleCheckerBindingsScopeID,
		schema.IdleCheckerBindingsEnabled, schema.IdleCheckerBindingsCreatedAt, schema.IdleCheckerBindingsUpdatedAt,
	}
}

// bindingScanner reads a row of idle_checker_bindings.
type bindingScanner struct{}

func (bindingScanner) Scan(r search.Row) (idlechecker.Binding, error) {
	var b idlechecker.Binding
	var scopeType string
	if err := r.Scan(&b.IdleCheckerID, &scopeType, &b.ScopeID, &b.Enabled, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return idlechecker.Binding{}, err
	}
	b.ScopeType = idlechecker.ScopeType(scopeType)
	return b, nil
}

// ListSessionChecks reads one page of the checks under each session of in.Sessions in one
// statement: the page and the skip apply to each session on its own. The gate is the READ of
// each session, and a session the acting user may not read is in Failed with Forbidden. The
// order is the checker id. It reads from the standby when the standby replayed the write
// positions of the request and records no audit entry.
func (s *Store) ListSessionChecks(ctx context.Context, in idlechecker.SessionCheckListInput) (idlechecker.SessionCheckLists, error) {
	return pipeline.ReadNested(ctx, s.std.Pipeline, sessionChecksRead{s: s, in: in})
}

type sessionChecksRead struct {
	s  *Store
	in idlechecker.SessionCheckListInput
}

func (sessionChecksRead) Requirement() rbac.NestedRequirement {
	return rbac.NestedRequirement{Op: idlechecker.ListSessionChecksOperation()}
}

func (sessionChecksRead) ReadTarget() db.ReadTarget { return db.ReadStandby }

func (r sessionChecksRead) Parents() []entity.SessionID { return r.in.Sessions }

// Targets is none: a check is read with its session, and the bit on the session decides the
// page.
func (sessionChecksRead) Targets(context.Context, pgx.Tx, []entity.SessionID) ([]entity.RuntimeID, error) {
	return nil, nil
}

func (r sessionChecksRead) Read(ctx context.Context, tx pgx.Tx, parents []entity.SessionID, _ pipeline.Readable) ([]idlechecker.SessionCheckList, error) {
	pages, err := search.Partitioned(ctx, r.s.checkSearcher, tx, search.Partition[idlechecker.SessionCheck, entity.SessionID]{
		Parents: parents,
		Column:  schema.SessionIdleChecksSessionID,
		Query: search.Query{
			Order:   []search.OrderBy{{Ref: search.Col(schema.SessionIdleChecksIdleCheckerID), Direction: query.Asc}},
			Page:    r.in.Page,
			Columns: checkColumns(),
			Skip:    r.in.Skip,
		},
		ParentKey: checkSession{},
	})
	if err != nil {
		return nil, err
	}
	out := make([]idlechecker.SessionCheckList, len(parents))
	for i, p := range parents {
		page, ok := pages[p]
		if !ok {
			page = query.Result[idlechecker.SessionCheck]{Items: []idlechecker.SessionCheck{}}
		}
		out[i] = idlechecker.SessionCheckList{SessionID: p, Page: page}
	}
	return out, nil
}

type checkSession struct{}

func (checkSession) ParentOf(c idlechecker.SessionCheck) entity.SessionID { return c.SessionID }

func checkColumns() []schema.AnyCol {
	return []schema.AnyCol{
		schema.SessionIdleChecksSessionID, schema.SessionIdleChecksIdleCheckerID, schema.SessionIdleChecksLastStatus,
		schema.SessionIdleChecksLastMessage, schema.SessionIdleChecksExpireAt, schema.SessionIdleChecksIsManual,
		schema.SessionIdleChecksManuallyTriggeredBy, schema.SessionIdleChecksUpdatedAt,
	}
}

// checkScanner reads a row of session_idle_checks.
type checkScanner struct{}

func (checkScanner) Scan(r search.Row) (idlechecker.SessionCheck, error) {
	var c idlechecker.SessionCheck
	var status string
	if err := r.Scan(&c.SessionID, &c.IdleCheckerID, &status, &c.LastMessage, &c.ExpireAt, &c.IsManual,
		&c.ManuallyTriggeredBy, &c.UpdatedAt); err != nil {
		return idlechecker.SessionCheck{}, err
	}
	c.LastStatus = idlechecker.Phase(status)
	return c, nil
}

// SessionChecks is the answer of a partial bulk exclude or include: the checks as they stand
// and the pairs that failed, each with the reason.
type SessionChecks = query.Partial[idlechecker.SessionPair, idlechecker.SessionCheck]

// ExcludeSessions leaves each session out of the checker of its pair. The gate is the UPDATE of
// each session; a refused pair is in Failed with Forbidden and the others run. A check row that
// does not exist is made, one that does is set to the excluded phase, and either way it is
// marked as set by the acting user. A session or a checker that does not exist is not found.
func (s *Store) ExcludeSessions(ctx context.Context, pairs []idlechecker.SessionPair) (SessionChecks, error) {
	return s.sessionBulk(ctx, pairs, true)
}

// IncludeSessions puts each session back under the checker of its pair: the check is set to the
// not-checked phase. The gate and the failures are those of ExcludeSessions.
func (s *Store) IncludeSessions(ctx context.Context, pairs []idlechecker.SessionPair) (SessionChecks, error) {
	return s.sessionBulk(ctx, pairs, false)
}

func (s *Store) sessionBulk(ctx context.Context, pairs []idlechecker.SessionPair, exclude bool) (SessionChecks, error) {
	w := sessionChecksWrite{s: s, pairs: pairs, exclude: exclude}
	if err := idlechecker.ValidateSessionPairs(w.op().CodeOperation, pairs); err != nil {
		return SessionChecks{}, err
	}
	return pipeline.WriteBulk(ctx, s.std.Pipeline, w)
}

type sessionChecksWrite struct {
	s       *Store
	pairs   []idlechecker.SessionPair
	exclude bool
}

func (w sessionChecksWrite) op() rbac.BulkOp {
	if w.exclude {
		return idlechecker.ExcludeSessionChecksOperation()
	}
	return idlechecker.IncludeSessionChecksOperation()
}

func (w sessionChecksWrite) Requirement() rbac.BulkRequirement {
	return rbac.BulkRequirement{Op: w.op(), Kind: rbac.BulkEntities}
}

func (w sessionChecksWrite) Items() []idlechecker.SessionPair { return w.pairs }

func (sessionChecksWrite) Targets(p idlechecker.SessionPair) []entity.RuntimeID { return p.Targets() }

func (w sessionChecksWrite) Write(ctx context.Context, tx pgx.Tx, p idlechecker.SessionPair) (idlechecker.SessionCheck, error) {
	code := w.op().CodeOperation
	q := w.s.q
	user, ok := requestctx.ActingUser(ctx)
	if !ok {
		return idlechecker.SessionCheck{}, errcode.NewEntity(idlechecker.Type(), code, errcode.Internal).WithMsg("the request has no acting user")
	}
	exists, err := q.SessionExists(ctx, tx, p.SessionID)
	if err != nil {
		return idlechecker.SessionCheck{}, db.TranslateError(err, idlechecker.Type(), code)
	}
	if !exists {
		return idlechecker.SessionCheck{}, errcode.NewEntity(entity.SessionKind{}.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("session %s does not exist", p.SessionID))
	}
	exists, err = q.IdleCheckerExists(ctx, tx, p.IdleCheckerID)
	if err != nil {
		return idlechecker.SessionCheck{}, db.TranslateError(err, idlechecker.Type(), code)
	}
	if !exists {
		return idlechecker.SessionCheck{}, errcode.NewEntity(idlechecker.Type(), code, errcode.NotFound).WithMsg(fmt.Sprintf("idle checker %s does not exist", p.IdleCheckerID))
	}
	uid := user.ID
	if w.exclude {
		r, err := q.ExcludeSessionIdleCheck(ctx, tx, sqlgen.ExcludeSessionIdleCheckParams{SessionID: p.SessionID, IdleCheckerID: p.IdleCheckerID, UserID: &uid})
		if err != nil {
			return idlechecker.SessionCheck{}, db.TranslateError(err, idlechecker.Type(), code)
		}
		return toSessionCheck(sqlgen.IncludeSessionIdleCheckRow(r)), nil
	}
	r, err := q.IncludeSessionIdleCheck(ctx, tx, sqlgen.IncludeSessionIdleCheckParams{SessionID: p.SessionID, IdleCheckerID: p.IdleCheckerID, UserID: &uid})
	if err != nil {
		return idlechecker.SessionCheck{}, db.TranslateError(err, idlechecker.Type(), code)
	}
	return toSessionCheck(r), nil
}

func toSessionCheck(r sqlgen.IncludeSessionIdleCheckRow) idlechecker.SessionCheck {
	c := idlechecker.SessionCheck{
		SessionID:           r.SessionID,
		IdleCheckerID:       r.IdleCheckerID,
		LastStatus:          idlechecker.Phase(r.LastStatus),
		IsManual:            r.IsManual,
		ManuallyTriggeredBy: r.ManuallyTriggeredBy,
		UpdatedAt:           r.UpdatedAt.Time,
	}
	if r.LastMessage.Valid {
		c.LastMessage = &r.LastMessage.String
	}
	if r.ExpireAt.Valid {
		c.ExpireAt = &r.ExpireAt.Time
	}
	return c
}
