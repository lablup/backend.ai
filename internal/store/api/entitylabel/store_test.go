package entitylabelstore_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entitylabel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/store/api/audit"
	entitylabelstore "github.com/lablup/backend.ai/internal/store/api/entitylabel"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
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

func (owners) Governed(context.Context, pgx.Tx, requestctx.ActorUser, rbacstore.ScopeQuery) (map[entity.RuntimeID]rbac.Permission, error) {
	return nil, nil
}

type dropAudit struct{}

func (dropAudit) Record(context.Context, pgx.Tx, audit.Entry) error { return nil }

type env struct {
	pool  *pgxpool.Pool
	store *entitylabelstore.Store
	grant owners
	admin context.Context
	user  context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	ctx := requestctx.WithRequestID(context.Background(), "request-1")
	ctx = requestctx.WithClientIP(ctx, netip.MustParseAddr("192.0.2.1"))
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(ctx, requestctx.UserActor(u, u))
}

func newEnv(t *testing.T) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	grant := owners{}
	store, err := entitylabelstore.New(entitylabelstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grant, singletons), Audit: dropAudit{}, Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: pool, store: store, grant: grant, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

func newOwner() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// labelRow is a row of entity_labels; typ is the entity type of the owner.
type labelRow struct {
	typ        entity.Type
	owner      uuid.UUID
	key, value string
}

func (e *env) label(t *testing.T, r labelRow) {
	t.Helper()
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO entity_labels (entity_type, entity_id, key, value) VALUES ($1, $2, $3, $4)`, string(r.typ), r.owner, r.key, r.value); err != nil {
		t.Fatal(err)
	}
}

// labelsFor gives the owner the labels k1..kn with the values v1..vn.
func (e *env) labelsFor(t *testing.T, owner uuid.UUID, n int) {
	t.Helper()
	for i := 1; i <= n; i++ {
		e.label(t, labelRow{typeDomain, owner, fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", n+1-i)})
	}
}

func keys(l entitylabel.List) []string {
	out := make([]string, len(l.Page.Items))
	for i, it := range l.Page.Items {
		out[i] = it.Key
	}
	return out
}

// listOf returns the list of the owner among the successes.
func listOf(t *testing.T, res entitylabelstore.Lists, owner uuid.UUID) entitylabel.List {
	t.Helper()
	for _, l := range res.Successes {
		if l.Owner.UUID == owner {
			return l
		}
	}
	t.Fatalf("no list of %s among %+v", owner, res.Successes)
	return entitylabel.List{}
}

// rts names the owners as entities of the type domain.
func rts(ids ...uuid.UUID) []entity.RuntimeID {
	out := make([]entity.RuntimeID, len(ids))
	for i, id := range ids {
		out[i] = entity.RuntimeID{Type: typeDomain, UUID: id}
	}
	return out
}

func intp(n int) *int { return &n }

func TestListLabelsUnderOwners(t *testing.T) {
	e := newEnv(t)
	a, b, none := newOwner(), newOwner(), newOwner()
	e.labelsFor(t, a, 5)
	e.labelsFor(t, b, 2)
	// A label of an entity of another type with the id of an owner is not a label of it.
	e.label(t, labelRow{"user", a, "other-type", "x"})

	t.Run("the page of each owner: limit, offset and total", func(t *testing.T) {
		res, err := e.store.List(e.admin, entitylabel.ListInput{
			Owners: rts(a, b, none),
			Order:  []query.Order[entitylabel.OrderField]{{Field: entitylabel.OrderKey, Direction: query.Asc}},
			Page:   query.Page{Limit: intp(2), Offset: intp(1)},
		})
		if err != nil || len(res.Failed) != 0 || len(res.Successes) != 3 {
			t.Fatalf("got %+v, %v", res, err)
		}
		la, lb, ln := listOf(t, res, a), listOf(t, res, b), listOf(t, res, none)
		if !slices.Equal(keys(la), []string{"k2", "k3"}) || la.Page.Total != 5 || !la.Page.HasNext || !la.Page.HasPrevious {
			t.Fatalf("list of a = %+v", la)
		}
		if !slices.Equal(keys(lb), []string{"k2"}) || lb.Page.Total != 2 || lb.Page.HasNext {
			t.Fatalf("list of b = %+v", lb)
		}
		if len(ln.Page.Items) != 0 || ln.Page.Total != 0 {
			t.Fatalf("list of the owner with no label = %+v", ln)
		}
	})
	t.Run("the lists are in the order of the owners", func(t *testing.T) {
		res, err := e.store.List(e.admin, entitylabel.ListInput{Owners: rts(b, none, a)})
		if err != nil {
			t.Fatal(err)
		}
		var got []uuid.UUID
		for _, l := range res.Successes {
			got = append(got, l.Owner.UUID)
		}
		if !slices.Equal(got, []uuid.UUID{b, none, a}) {
			t.Fatalf("owners = %v", got)
		}
	})
	t.Run("an offset past the labels of an owner keeps its total", func(t *testing.T) {
		res, err := e.store.List(e.admin, entitylabel.ListInput{
			Owners: rts(a, b), Page: query.Page{Offset: intp(3)},
		})
		if err != nil {
			t.Fatal(err)
		}
		if l := listOf(t, res, b); len(l.Page.Items) != 0 || l.Page.Total != 2 {
			t.Fatalf("list of b = %+v, want no item and the total 2", l)
		}
		if l := listOf(t, res, a); len(l.Page.Items) != 2 || l.Page.Total != 5 {
			t.Fatalf("list of a = %+v", l)
		}
	})
	t.Run("the order by value descending", func(t *testing.T) {
		res, err := e.store.List(e.admin, entitylabel.ListInput{
			Owners: rts(a),
			Order:  []query.Order[entitylabel.OrderField]{{Field: entitylabel.OrderValue, Direction: query.Desc}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := keys(listOf(t, res, a)); !slices.Equal(got, []string{"k1", "k2", "k3", "k4", "k5"}) {
			t.Fatalf("keys = %v", got)
		}
	})
	t.Run("the filter applies to each owner: the key and the value of one label", func(t *testing.T) {
		k, v := "k2", "v4"
		res, err := e.store.List(e.admin, entitylabel.ListInput{
			Owners: rts(a, b),
			Filter: query.EntityLabelFilter{Key: &query.StringFilter{Equals: &k}, Value: &query.StringFilter{Equals: &v}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := keys(listOf(t, res, a)); !slices.Equal(got, []string{"k2"}) {
			t.Fatalf("keys of a = %v", got)
		}
		if l := listOf(t, res, b); len(l.Page.Items) != 0 || l.Page.Total != 0 {
			t.Fatalf("list of b = %+v", l)
		}
	})
	t.Run("a filter with no operator is invalid input", func(t *testing.T) {
		_, err := e.store.List(e.admin, entitylabel.ListInput{
			Owners: rts(a), Filter: query.EntityLabelFilter{Key: &query.StringFilter{}},
		})
		if !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("skip total reads no count, skip items reads no label", func(t *testing.T) {
		res, err := e.store.List(e.admin, entitylabel.ListInput{Owners: rts(a), Skip: query.Skip{Items: true}})
		if err != nil {
			t.Fatal(err)
		}
		if l := listOf(t, res, a); len(l.Page.Items) != 0 || l.Page.Total != 5 {
			t.Fatalf("skip items: %+v", l)
		}
		res, err = e.store.List(e.admin, entitylabel.ListInput{Owners: rts(a), Skip: query.Skip{Total: true}})
		if err != nil {
			t.Fatal(err)
		}
		if l := listOf(t, res, a); len(l.Page.Items) != 5 {
			t.Fatalf("skip total: %+v", l)
		}
	})
	t.Run("no entity type is invalid input", func(t *testing.T) {
		_, err := e.store.List(e.admin, entitylabel.ListInput{Owners: []entity.RuntimeID{{UUID: a}}})
		if !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("owners of different entity types are invalid input", func(t *testing.T) {
		_, err := e.store.List(e.admin, entitylabel.ListInput{Owners: []entity.RuntimeID{{Type: typeDomain, UUID: a}, {Type: "user", UUID: b}}})
		if !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("an owner named twice is invalid input", func(t *testing.T) {
		_, err := e.store.List(e.admin, entitylabel.ListInput{Owners: rts(a, a)})
		if !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("got %v", err)
		}
	})
	t.Run("no owner is an empty answer", func(t *testing.T) {
		res, err := e.store.List(e.admin, entitylabel.ListInput{})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
	})
}

func TestListLabelsPermission(t *testing.T) {
	e := newEnv(t)
	a, b := newOwner(), newOwner()
	e.labelsFor(t, a, 3)
	e.labelsFor(t, b, 3)
	ra := entity.RuntimeID{Type: typeDomain, UUID: a}

	t.Run("the labels of a readable owner are read with it, those of the other owner are a refusal", func(t *testing.T) {
		e.grant[ra] = rbac.PermissionRead
		defer delete(e.grant, ra)
		res, err := e.store.List(e.user, entitylabel.ListInput{Owners: rts(a, b)})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Successes) != 1 || len(res.Failed) != 1 {
			t.Fatalf("got %+v", res)
		}
		if l := listOf(t, res, a); l.Page.Total != 3 {
			t.Fatalf("list of a = %+v", l)
		}
		if f := res.Failed[0]; f.ID.UUID() != b || !errors.Is(f.Err, errcode.Forbidden) {
			t.Fatalf("failed = %+v", f)
		}
	})
	t.Run("every owner refused", func(t *testing.T) {
		res, err := e.store.List(e.user, entitylabel.ListInput{Owners: rts(a, b)})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 2 {
			t.Fatalf("got %+v, %v", res, err)
		}
	})
	t.Run("an owner the user may update but not read is refused", func(t *testing.T) {
		e.grant[ra] = rbac.PermissionUpdate
		defer delete(e.grant, ra)
		res, err := e.store.List(e.user, entitylabel.ListInput{Owners: rts(a)})
		if err != nil || len(res.Successes) != 0 || len(res.Failed) != 1 {
			t.Fatalf("got %+v, %v", res, err)
		}
	})
	t.Run("a superadmin reads every owner", func(t *testing.T) {
		res, err := e.store.List(e.admin, entitylabel.ListInput{Owners: rts(a, b)})
		if err != nil || len(res.Successes) != 2 || len(res.Failed) != 0 {
			t.Fatalf("got %+v, %v", res, err)
		}
	})
	t.Run("a monitor reads every owner", func(t *testing.T) {
		res, err := e.store.List(userCtx(rbac.Monitor), entitylabel.ListInput{Owners: rts(a, b)})
		if err != nil || len(res.Successes) != 2 {
			t.Fatalf("got %+v, %v", res, err)
		}
	})
	t.Run("no acting user is unauthorized", func(t *testing.T) {
		_, err := e.store.List(requestctx.WithRequestID(context.Background(), "r"), entitylabel.ListInput{Owners: rts(a)})
		if !errors.Is(err, errcode.Unauthorized) {
			t.Fatalf("got %v", err)
		}
	})
}

// explainDB runs EXPLAIN of each statement it is given with sequential scans turned off, in
// the transaction of the statement, and keeps the plans: a Seq Scan that remains has no index
// to use.
type explainDB struct {
	tx    pgx.Tx
	plans [][]byte
}

func (d *explainDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	var raw []byte
	if err := d.tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+sql, args...).Scan(&raw); err != nil {
		return nil, err
	}
	d.plans = append(d.plans, raw)
	return d.tx.Query(ctx, sql, args...)
}

func (d *explainDB) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return d.tx.QueryRow(ctx, sql, args...)
}

func TestEveryOrderHasAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := entitylabelstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

// The statements that List runs (the page and, for an offset past the labels, the count) read
// entity_labels by index for every order, with a filter and with an offset.
func TestListLabelsUsesTheIndexes(t *testing.T) {
	e := newEnv(t)
	for _, field := range []entitylabel.OrderField{entitylabel.OrderCreatedAt, entitylabel.OrderKey, entitylabel.OrderValue} {
		for _, dir := range []query.Direction{query.Asc, query.Desc} {
			for _, offset := range []int{0, 5} {
				in := entitylabel.ListInput{
					Owners: rts(newOwner(), newOwner()),
					Filter: query.EntityLabelFilter{Key: &query.StringFilter{StartsWith: strPtr("k")}},
					Order:  []query.Order[entitylabel.OrderField]{{Field: field, Direction: dir}},
					Page:   query.Page{Offset: intp(offset)},
				}
				plans := e.explain(t, in)
				if len(plans) == 0 {
					t.Fatalf("order %d direction %d offset %d ran no statement", field, dir, offset)
				}
				for _, raw := range plans {
					if bytes.Contains(raw, []byte("Seq Scan")) {
						t.Errorf("order %d direction %d offset %d has a Seq Scan:\n%s", field, dir, offset, raw)
					}
				}
			}
		}
	}
}

func (e *env) explain(t *testing.T, in entitylabel.ListInput) [][]byte {
	t.Helper()
	tx, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL enable_seqscan = off"); err != nil {
		t.Fatal(err)
	}
	d := &explainDB{tx: tx}
	if _, err := e.store.PageWith(t.Context(), d, in); err != nil {
		t.Fatal(err)
	}
	return d.plans
}

func strPtr(s string) *string { return &s }
