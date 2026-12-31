package auditlogstore_test

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/auditlog"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	auditlogstore "github.com/lablup/backend.ai/internal/store/api/auditlog"
	"github.com/lablup/backend.ai/internal/store/api/clientipmasking/clientipmaskingstoretest"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
	"github.com/lablup/backend.ai/internal/store/common/schema"
)

const typeDomain entity.Type = "domain"

// owners is the PermissionReader of the tests: the bits a user holds on the owners it names.
type owners map[entity.RuntimeID]rbac.Permission

func (o owners) Owned(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, ids []entity.RuntimeID) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(ids))
	for _, id := range ids {
		out[id] = o[id]
	}
	return out, nil
}

func (o owners) Governed(_ context.Context, _ pgx.Tx, _ requestctx.ActorUser, q rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	out := make(map[entity.RuntimeID]rbac.Permission, len(q.Scopes))
	for _, scope := range q.Scopes {
		out[scope] = o[scope]
	}
	return out, nil
}

type env struct {
	pool  *pgxpool.Pool
	store *auditlogstore.Store
	grant owners
	// global is the global singleton: a bit granted on it is the global READ of the records.
	global entity.RuntimeID
	admin  context.Context
	user   context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T, settle time.Duration) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	grant := owners{}
	store, err := auditlogstore.New(auditlogstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grant, singletons), Positions: writepos.New(), Audit: clientipmaskingstoretest.Recorder(t)},
		Options:  auditlogstore.Options{Settle: settle},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: pool, store: store, grant: grant, global: singletons.Global, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

type logRow struct {
	typ       entity.Type
	id        uuid.UUID
	status    string
	operation string
	user      *uuid.UUID
	at        time.Time
	scopes    []entity.RuntimeID
}

func (e *env) insert(t *testing.T, r logRow) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if r.status == "" {
		r.status = "success"
	}
	if r.operation == "" {
		r.operation = "update"
	}
	if r.at.IsZero() {
		r.at = time.Now().Add(-time.Hour)
	}
	_, err := e.pool.Exec(t.Context(),
		`INSERT INTO audit_logs (id, entity_type, entity_id, operation, action_name, created_at, action_id, description, status, triggered_by, action_kind)
		 VALUES ($1, $2, $3, $4, 'update_domain', $5, $6, 'Success', $7, $8, 'single_entity')`,
		id, string(r.typ), r.id, r.operation, r.at, uuid.Must(uuid.NewV7()), r.status, r.user)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range r.scopes {
		if _, err := e.pool.Exec(t.Context(),
			`INSERT INTO audit_log_scopes (audit_log_id, scope_type, scope_id) VALUES ($1, $2, $3)`, id, string(s.Type), s.UUID); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func ids(rs []auditlog.Record) []uuid.UUID {
	out := make([]uuid.UUID, len(rs))
	for i, r := range rs {
		out[i] = r.ID.UUID()
	}
	return out
}

func equal(a, b []uuid.UUID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestGlobalSearchIsNewestFirstWithScopesAndTotal(t *testing.T) {
	e := newEnv(t, 0)
	d := uuid.Must(uuid.NewV7())
	scope := entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
	old := e.insert(t, logRow{typ: typeDomain, id: d, at: time.Now().Add(-2 * time.Hour)})
	recent := e.insert(t, logRow{typ: typeDomain, id: d, scopes: []entity.RuntimeID{scope}})
	res, err := e.store.GlobalSearch(e.admin, auditlog.SearchInput{Filter: auditlog.Filter{
		EntityID: &query.UUIDFilter{Equals: &d},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if want := []uuid.UUID{recent, old}; !equal(ids(res.Items), want) || res.Total != 2 {
		t.Fatalf("items = %v total = %d, want %v and 2", ids(res.Items), res.Total, want)
	}
	if got := res.Items[0].Scopes; len(got) != 1 || got[0].ID != scope.UUID || res.Items[1].Scopes == nil {
		t.Fatalf("scopes = %v / %v", got, res.Items[1].Scopes)
	}
}

func TestGlobalSearchNeedsTheGlobalRead(t *testing.T) {
	e := newEnv(t, 0)
	if _, err := e.store.GlobalSearch(e.user, auditlog.SearchInput{}); err == nil {
		t.Fatal("a user without the global READ read the records")
	}
}

func TestScopedSearchReadsTheTargetAndItsScopes(t *testing.T) {
	e := newEnv(t, 0)
	d := entity.RuntimeID{Type: typeDomain, UUID: uuid.Must(uuid.NewV7())}
	other := uuid.Must(uuid.NewV7())
	own := e.insert(t, logRow{typ: typeDomain, id: d.UUID})
	bulk := e.insert(t, logRow{typ: "project", id: other, scopes: []entity.RuntimeID{d}})
	e.insert(t, logRow{typ: typeDomain, id: other})
	e.grant[d] = rbac.PermissionRead
	res, err := e.store.ScopedSearch(e.user, []auditlog.Target{{Entity: &d}}, auditlog.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	got := ids(res.Items)
	slices.SortFunc(got, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	want := []uuid.UUID{own, bulk}
	slices.SortFunc(want, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if res.Total != 2 || !equal(got, want) {
		t.Fatalf("items = %v total = %d, want %v", got, res.Total, want)
	}
}

func TestScopedSearchRefusesWithoutTheTargetRead(t *testing.T) {
	e := newEnv(t, 0)
	d := entity.RuntimeID{Type: typeDomain, UUID: uuid.Must(uuid.NewV7())}
	e.insert(t, logRow{typ: typeDomain, id: d.UUID})
	_, err := e.store.ScopedSearch(e.user, []auditlog.Target{{Entity: &d}}, auditlog.SearchInput{})
	if err == nil {
		t.Fatal("a user without READ on the target read its records")
	}
	if _, err := e.store.ScopedSearch(e.admin, []auditlog.Target{{Entity: &d}}, auditlog.SearchInput{}); err != nil {
		t.Fatalf("the global READ was refused: %v", err)
	}
}

func TestScopedSearchOfAUserReadsTheRequestsTheUserMade(t *testing.T) {
	e := newEnv(t, 0)
	user := uuid.Must(uuid.NewV7())
	u := entity.NewID[entity.UserKind](user)
	mine := e.insert(t, logRow{typ: typeDomain, id: uuid.Must(uuid.NewV7()), user: &user})
	e.insert(t, logRow{typ: typeDomain, id: uuid.Must(uuid.NewV7())})
	e.grant[u.Runtime()] = rbac.PermissionRead
	res, err := e.store.ScopedSearch(e.user, []auditlog.Target{{User: &u}}, auditlog.SearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if !equal(ids(res.Items), []uuid.UUID{mine}) {
		t.Fatalf("items = %v, want %v", ids(res.Items), mine)
	}
}

func TestCursorSearchLeavesOutTheSettleWindowAndPages(t *testing.T) {
	e := newEnv(t, time.Minute)
	d := uuid.Must(uuid.NewV7())
	first := e.insert(t, logRow{typ: typeDomain, id: d, at: time.Now().Add(-3 * time.Hour)})
	second := e.insert(t, logRow{typ: typeDomain, id: d, at: time.Now().Add(-2 * time.Hour)})
	e.insert(t, logRow{typ: typeDomain, id: d, at: time.Now()})
	limit := 1
	filter := auditlog.Filter{EntityID: &query.UUIDFilter{Equals: &d}}
	page, err := e.store.GlobalCursorSearch(e.admin, auditlog.CursorSearchInput{Filter: filter, Limit: &limit})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].Record.ID.UUID() != second || !page.HasNext {
		t.Fatalf("first page = %+v, want %v and a next page", page, second)
	}
	next, err := e.store.GlobalCursorSearch(e.admin, auditlog.CursorSearchInput{Filter: filter, Limit: &limit, After: &page.Items[0].Cursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(next.Items) != 1 || next.Items[0].Record.ID.UUID() != first || next.HasNext {
		t.Fatalf("second page = %+v, want %v", next, first)
	}
}

func TestFilterMatchesEnumsAndNesting(t *testing.T) {
	e := newEnv(t, 0)
	d := uuid.Must(uuid.NewV7())
	e.insert(t, logRow{typ: typeDomain, id: d, status: "success", operation: "create"})
	denied := e.insert(t, logRow{typ: typeDomain, id: d, status: "denied", operation: "update"})
	e.insert(t, logRow{typ: typeDomain, id: d, status: "error", operation: "update"})
	status := auditlog.StatusDenied
	op := auditlog.OperationUpdate
	res, err := e.store.GlobalSearch(e.admin, auditlog.SearchInput{Filter: auditlog.Filter{
		EntityID: &query.UUIDFilter{Equals: &d},
		And:      []auditlog.Filter{{Operation: &query.EnumFilter[auditlog.Operation]{Equals: &op}}, {Status: &query.EnumFilter[auditlog.Status]{Equals: &status}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !equal(ids(res.Items), []uuid.UUID{denied}) {
		t.Fatalf("items = %v, want %v", ids(res.Items), denied)
	}
}

func TestAggregateCountsByGroup(t *testing.T) {
	e := newEnv(t, 0)
	d := uuid.Must(uuid.NewV7())
	e.insert(t, logRow{typ: typeDomain, id: d, status: "success"})
	e.insert(t, logRow{typ: typeDomain, id: d, status: "success"})
	e.insert(t, logRow{typ: typeDomain, id: d, status: "denied"})
	after := time.Now().Add(-24 * time.Hour)
	in := auditlog.AggregateInput{
		Filter:  auditlog.Filter{CreatedAt: &query.TimeFilter{After: &after}, EntityID: &query.UUIDFilter{Equals: &d}},
		GroupBy: []auditlog.Group{{Field: auditlog.GroupStatus}},
		Order:   []query.Order[auditlog.AggregatePart]{{Field: auditlog.PartCount, Direction: query.Desc}},
	}
	res, err := e.store.GlobalAggregate(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if res.Total.Count != 3 || len(res.Groups) != 2 || res.Groups[0].Values.Count != 2 || *res.Groups[0].Keys[0].Text != "success" {
		t.Fatalf("aggregate = %+v", res)
	}
	in.Filter.CreatedAt = nil
	if _, err := e.store.GlobalAggregate(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an aggregate without createdAt gave %v, want InvalidInput", err)
	}
}

// The address of a record follows the masking policy of the audit logs, else the default
// policy, and a drop policy leaves the address out.
func TestSearchMasksTheAddress(t *testing.T) {
	e := newEnv(t, 0)
	id := e.insert(t, logRow{typ: typeDomain, id: uuid.Must(uuid.NewV7())})
	if _, err := e.pool.Exec(t.Context(), `UPDATE audit_logs SET client_ip = '203.0.113.77' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	addressOf := func() *string {
		res, err := e.store.GlobalSearch(e.admin, auditlog.SearchInput{})
		if err != nil || len(res.Items) != 1 {
			t.Fatalf("GlobalSearch = %+v, %v", res, err)
		}
		return res.Items[0].ClientIP
	}
	if got := addressOf(); got == nil || *got != "203.0.113.77" {
		t.Fatalf("without a policy = %v, want the address", got)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO client_ip_masking_policies (target_type, mode) VALUES ('default', 'truncate')`); err != nil {
		t.Fatal(err)
	}
	if got := addressOf(); got == nil || *got != "203.0.113.0" {
		t.Fatalf("default truncate = %v, want 203.0.113.0", got)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO client_ip_masking_policies (target_type, mode) VALUES ('audit_logs', 'drop')`); err != nil {
		t.Fatal(err)
	}
	if got := addressOf(); got != nil {
		t.Fatalf("audit_logs drop = %v, want none", *got)
	}
}

// The cursor search masks too, and an IPv6 address keeps the prefix of the policy.
func TestCursorSearchMasksAnIPv6Address(t *testing.T) {
	e := newEnv(t, 0)
	id := e.insert(t, logRow{typ: typeDomain, id: uuid.Must(uuid.NewV7())})
	if _, err := e.pool.Exec(t.Context(), `UPDATE audit_logs SET client_ip = '2001:db8:1:2:3:4:5:6' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO client_ip_masking_policies (target_type, mode, ipv6_prefix) VALUES ('audit_logs', 'truncate', 32)`); err != nil {
		t.Fatal(err)
	}
	page, err := e.store.GlobalCursorSearch(e.admin, auditlog.CursorSearchInput{})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("GlobalCursorSearch = %+v, %v", page, err)
	}
	if got := page.Items[0].Record.ClientIP; got == nil || *got != "2001:db8::" {
		t.Fatalf("truncated IPv6 address = %v, want 2001:db8::", got)
	}
}

func TestNotConditionsMatchTheRowsWithNullColumns(t *testing.T) {
	e := newEnv(t, 0)
	name := "null_probe"
	insert := func(withValues bool) uuid.UUID {
		id := uuid.Must(uuid.NewV7())
		var typ, request, kind *string
		var entityID, user, actedAs *uuid.UUID
		if withValues {
			s, k, r := "domain", "single_entity", "req-1"
			typ, kind, request = &s, &k, &r
			u := uuid.Must(uuid.NewV7())
			entityID, user, actedAs = &u, &u, &u
		}
		if _, err := e.pool.Exec(t.Context(),
			`INSERT INTO audit_logs (id, entity_type, entity_id, operation, action_name, created_at, action_id, description, status, triggered_by, acted_as, request_id, action_kind)
			 VALUES ($1, $2, $3, 'update', $4, now() - interval '1 hour', $5, 'Success', 'success', $6, $7, $8, $9)`,
			id, typ, entityID, name, uuid.Must(uuid.NewV7()), user, actedAs, request, kind); err != nil {
			t.Fatal(err)
		}
		return id
	}
	withNulls, withValues := insert(false), insert(true)
	other := uuid.Must(uuid.NewV7())
	text := "other"
	cases := map[string]auditlog.Filter{
		"entity type":  {EntityType: &query.StringFilter{NotEquals: &text}},
		"request id":   {RequestID: &query.StringFilter{NotEquals: &text}},
		"action kind":  {ActionKind: &query.EnumFilter[auditlog.ActionKind]{NotIn: []auditlog.ActionKind{auditlog.KindBulk}}},
		"entity id":    {EntityID: &query.UUIDFilter{NotEquals: &other}},
		"triggered by": {TriggeredBy: &query.UUIDFilter{NotIn: []uuid.UUID{other}}},
		"acted as":     {ActedAs: &query.UUIDFilter{NotEquals: &other}},
	}
	for label, f := range cases {
		f := auditlog.Filter{And: []auditlog.Filter{{ActionName: &query.StringFilter{Equals: &name}}, f}}
		res, err := e.store.GlobalSearch(e.admin, auditlog.SearchInput{Filter: f})
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		got := map[uuid.UUID]bool{}
		for _, id := range ids(res.Items) {
			got[id] = true
		}
		if !got[withNulls] || !got[withValues] {
			t.Errorf("%s: items = %v, want both the row with NULL columns %v and the row with values %v", label, ids(res.Items), withNulls, withValues)
		}
	}
}

// The search has no order field of its own: it reads the newest record first. The check runs
// the order by created_at in both directions.
func TestOrdersUseAnIndex(t *testing.T) {
	e := newEnv(t, 0)
	orders := search.OrderMap[int]{0: search.Col(schema.AuditLogsCreatedAt)}
	searchtest.CheckOrderIndexes(t, e.pool, auditlogstore.SpecOf(e.store), orders)
}

func TestSearchScopesReadsThePageOfAReadableRecord(t *testing.T) {
	e := newEnv(t, 0)
	d := entity.RuntimeID{Type: typeDomain, UUID: uuid.Must(uuid.NewV7())}
	scopes := []entity.RuntimeID{
		{Type: "project", UUID: uuid.Must(uuid.NewV7())},
		{Type: "project", UUID: uuid.Must(uuid.NewV7())},
		{Type: "user", UUID: uuid.Must(uuid.NewV7())},
	}
	id := entity.NewFieldID[entity.AuditLogKind](e.insert(t, logRow{typ: typeDomain, id: d.UUID, scopes: scopes}))
	e.grant[d] = rbac.PermissionRead
	res, err := e.store.SearchScopes(e.user, id, query.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 3 || len(res.Items) != 3 || res.HasNext {
		t.Fatalf("items = %v total = %d next = %v", res.Items, res.Total, res.HasNext)
	}
	for i := 1; i < len(res.Items); i++ {
		a, b := res.Items[i-1], res.Items[i]
		if a.Type > b.Type || (a.Type == b.Type && bytes.Compare(a.ID[:], b.ID[:]) > 0) {
			t.Fatalf("scopes are not in the order of type and id: %v", res.Items)
		}
	}
	limit, offset := 2, 2
	rest, err := e.store.SearchScopes(e.user, id, query.Page{Limit: &limit, Offset: &offset})
	if err != nil {
		t.Fatal(err)
	}
	if rest.Total != 3 || len(rest.Items) != 1 || rest.HasNext || !rest.HasPrevious || rest.Items[0] != res.Items[2] {
		t.Fatalf("the last page = %v total = %d", rest.Items, rest.Total)
	}
}

func TestSearchScopesPassesOnAnyOneCandidate(t *testing.T) {
	scope := entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
	trigger := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	for name, readable := range map[string]entity.RuntimeID{
		"the scope the record recorded":  scope,
		"the user who triggered":         trigger.Runtime(),
		"the entity the record is about": {Type: typeDomain, UUID: uuid.Nil},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t, 0)
			d := entity.RuntimeID{Type: typeDomain, UUID: uuid.Must(uuid.NewV7())}
			if readable.UUID == uuid.Nil {
				readable = d
			}
			tu := trigger.UUID()
			id := entity.NewFieldID[entity.AuditLogKind](e.insert(t, logRow{typ: typeDomain, id: d.UUID, user: &tu, scopes: []entity.RuntimeID{scope}}))
			if _, err := e.store.SearchScopes(e.user, id, query.Page{}); err == nil {
				t.Fatal("a user that reads no candidate read the scopes")
			}
			e.grant[readable] = rbac.PermissionRead
			if _, err := e.store.SearchScopes(e.user, id, query.Page{}); err != nil {
				t.Fatalf("the READ of a candidate was refused: %v", err)
			}
		})
	}
}

func TestSearchScopesNeedsAReadOrTheGlobalRead(t *testing.T) {
	e := newEnv(t, 0)
	d := entity.RuntimeID{Type: typeDomain, UUID: uuid.Must(uuid.NewV7())}
	id := entity.NewFieldID[entity.AuditLogKind](e.insert(t, logRow{typ: typeDomain, id: d.UUID}))
	e.grant[d] = rbac.PermissionUpdate
	if _, err := e.store.SearchScopes(e.user, id, query.Page{}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a user with no READ on a candidate: %v", err)
	}
	res, err := e.store.SearchScopes(e.admin, id, query.Page{})
	if err != nil || res.Total != 0 || res.Items == nil {
		t.Fatalf("a superadmin read %v, %v", res, err)
	}
}

func TestSearchScopesOfAMissingRecord(t *testing.T) {
	e := newEnv(t, 0)
	id := entity.NewFieldID[entity.AuditLogKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.SearchScopes(e.admin, id, query.Page{}); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("a superadmin: %v, want NotFound", err)
	}
	if _, err := e.store.SearchScopes(e.user, id, query.Page{}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a user: %v, want the answer of a refusal", err)
	}
}

func TestSearchScopesPassesOnTheGlobalReadAlone(t *testing.T) {
	e := newEnv(t, 0)
	d := entity.RuntimeID{Type: typeDomain, UUID: uuid.Must(uuid.NewV7())}
	scope := entity.RuntimeID{Type: "project", UUID: uuid.Must(uuid.NewV7())}
	id := entity.NewFieldID[entity.AuditLogKind](e.insert(t, logRow{typ: typeDomain, id: d.UUID, scopes: []entity.RuntimeID{scope}}))
	if _, err := e.store.SearchScopes(e.user, id, query.Page{}); err == nil {
		t.Fatal("a user with no READ read the scopes")
	}
	e.grant[e.global] = rbac.PermissionRead
	res, err := e.store.SearchScopes(e.user, id, query.Page{})
	if err != nil || res.Total != 1 {
		t.Fatalf("the global READ was refused: %v, %v", res, err)
	}
}

func TestSearchScopesOfAMissingRecordForTheGlobalRead(t *testing.T) {
	e := newEnv(t, 0)
	e.grant[e.global] = rbac.PermissionRead
	id := entity.NewFieldID[entity.AuditLogKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.SearchScopes(e.user, id, query.Page{}); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("got %v, want NotFound", err)
	}
}
