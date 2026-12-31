package usagebucketstore_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/pipeline"
	rbacstore "github.com/lablup/backend.ai/internal/store/api/rbac"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
	usagebucketstore "github.com/lablup/backend.ai/internal/store/api/usagebucket"
	"github.com/lablup/backend.ai/internal/store/api/writepos"
	"github.com/lablup/backend.ai/internal/store/common/db"
)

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

type env struct {
	pool  *pgxpool.Pool
	kind  usagebucket.Kind
	store *usagebucketstore.Store
	grant owners
	admin context.Context
	user  context.Context
}

func userCtx(role rbac.SystemRole) context.Context {
	user := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	u := requestctx.ActorUser{ID: user, Role: role}
	return requestctx.WithActor(requestctx.WithRequestID(context.Background(), "request-1"), requestctx.UserActor(u, u))
}

func newEnv(t *testing.T, kind usagebucket.Kind) *env {
	t.Helper()
	pool := dbtest.New(t)
	singletons, err := rbacstore.LoadSingletons(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	grant := owners{}
	store, err := usagebucketstore.New(kind, usagebucketstore.Deps{
		Pipeline: pipeline.Env{Pools: db.NewPools(pool, nil, nil, ""), Gate: rbacstore.NewGate(grant, singletons), Positions: writepos.New()},
	})
	if err != nil {
		t.Fatal(err)
	}
	return &env{pool: pool, kind: kind, store: store, grant: grant, admin: userCtx(rbac.Superadmin), user: userCtx(rbac.User)}
}

// eachKind runs the test once for each kind of usage bucket.
func eachKind(t *testing.T, run func(t *testing.T, e *env)) {
	t.Helper()
	for _, k := range []usagebucket.Kind{usagebucket.KindDomain, usagebucket.KindProject, usagebucket.KindUser} {
		t.Run(string(k.Type()), func(t *testing.T) { run(t, newEnv(t, k)) })
	}
}

func day(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC) }

func rgID(id uuid.UUID) entity.ResourceGroupID { return entity.NewID[entity.ResourceGroupKind](id) }

// slotTypeID returns the id of the slot type of the name, adding it when it is missing.
func (e *env) slotTypeID(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `SELECT id FROM resource_slot_types WHERE slot_name = $1`, name).Scan(&id)
	if err == nil {
		return id
	}
	if err := e.pool.QueryRow(t.Context(),
		`INSERT INTO resource_slot_types (slot_name, slot_type) VALUES ($1, 'count') RETURNING id`, name).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

type bucketRow struct {
	rg      uuid.UUID
	domain  uuid.UUID
	project uuid.UUID
	user    uuid.UUID
	start   time.Time
	end     time.Time
	// slots maps a slot name to {usage, capacity}.
	slots map[string][2]string
}

// insert adds a bucket of the kind of the env and its slots, and returns its id.
func (e *env) insert(t *testing.T, r bucketRow) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if r.rg == uuid.Nil {
		r.rg = uuid.Must(uuid.NewV7())
	}
	if r.domain == uuid.Nil {
		r.domain = uuid.Must(uuid.NewV7())
	}
	if r.project == uuid.Nil {
		r.project = uuid.Must(uuid.NewV7())
	}
	if r.user == uuid.Nil {
		r.user = uuid.Must(uuid.NewV7())
	}
	if r.start.IsZero() {
		r.start = day(1)
	}
	if r.end.IsZero() {
		r.end = r.start
	}
	var err error
	switch e.kind {
	case usagebucket.KindDomain:
		_, err = e.pool.Exec(t.Context(), `INSERT INTO domain_usage_buckets (id, resource_group_id, domain_id, period_start, period_end)
			VALUES ($1, $2, $3, $4, $5)`, id, r.rg, r.domain, r.start, r.end)
	case usagebucket.KindProject:
		_, err = e.pool.Exec(t.Context(), `INSERT INTO project_usage_buckets (id, resource_group_id, domain_id, project_id, period_start, period_end)
			VALUES ($1, $2, $3, $4, $5, $6)`, id, r.rg, r.domain, r.project, r.start, r.end)
	case usagebucket.KindUser:
		_, err = e.pool.Exec(t.Context(), `INSERT INTO user_usage_buckets (id, resource_group_id, domain_id, project_id, user_id, period_start, period_end)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, r.rg, r.domain, r.project, r.user, r.start, r.end)
	}
	if err != nil {
		t.Fatal(err)
	}
	table := map[usagebucket.Kind]string{
		usagebucket.KindDomain: "domain_usage_bucket_slots", usagebucket.KindProject: "project_usage_bucket_slots", usagebucket.KindUser: "user_usage_bucket_slots",
	}[e.kind]
	for name, v := range r.slots {
		if _, err := e.pool.Exec(t.Context(),
			`INSERT INTO `+table+` (usage_bucket_id, resource_slot_type_id, resource_usage, capacity) VALUES ($1, $2, $3::numeric, $4::numeric)`,
			id, e.slotTypeID(t, name), v[0], v[1]); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func ids(bs []usagebucket.Bucket) []uuid.UUID {
	out := make([]uuid.UUID, len(bs))
	for i, b := range bs {
		out[i] = b.ID
	}
	return out
}

func sorted(ids []uuid.UUID) []uuid.UUID {
	out := slices.Clone(ids)
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out
}

func TestGlobalSearchReadsTheSlotsAndPagesNewestPeriodFirst(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		old := e.insert(t, bucketRow{start: day(1), slots: map[string][2]string{"cpu": {"10", "8"}}})
		mid := e.insert(t, bucketRow{start: day(2), end: day(3), slots: map[string][2]string{"cpu": {"6", "0"}, "mem": {"1.5", "4"}}})
		newest := e.insert(t, bucketRow{start: day(4)})

		res, err := e.store.GlobalSearch(e.admin, usagebucket.SearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 3 || !slices.Equal(ids(res.Items), []uuid.UUID{newest, mid, old}) {
			t.Fatalf("items = %v total = %d, want %v", ids(res.Items), res.Total, []uuid.UUID{newest, mid, old})
		}
		got := res.Items[1]
		// capacity is a numeric with a scale of 6: 4 is read as 4.000000.
		if len(got.Slots) != 2 || got.Slots[0].Name != "cpu" || got.Slots[0].Usage != "6" || got.Slots[1].Name != "mem" || got.Slots[1].Capacity != "4.000000" {
			t.Errorf("slots = %+v", got.Slots)
		}
		if got.Days() != 2 || !got.PeriodStart.Equal(day(2)) || !got.PeriodEnd.Equal(day(3)) {
			t.Errorf("period = %v %v", got.PeriodStart, got.PeriodEnd)
		}
		if len(res.Items[0].Slots) != 0 {
			t.Errorf("a bucket with no slot has %+v", res.Items[0].Slots)
		}

		limit, offset := 1, 1
		page, err := e.store.GlobalSearch(e.admin, usagebucket.SearchInput{Page: query.Page{Limit: &limit, Offset: &offset}})
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 3 || !slices.Equal(ids(page.Items), []uuid.UUID{mid}) {
			t.Errorf("page = %v total = %d", ids(page.Items), page.Total)
		}
	})
}

func TestGlobalSearchNeedsTheGlobalRead(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		e.insert(t, bucketRow{})
		if _, err := e.store.GlobalSearch(e.user, usagebucket.SearchInput{}); err == nil {
			t.Fatal("a user without the global READ read the buckets")
		}
	})
}

func TestSearchFiltersByIDResourceGroupAndPeriod(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		rg := uuid.Must(uuid.NewV7())
		a := e.insert(t, bucketRow{rg: rg, start: day(1)})
		b := e.insert(t, bucketRow{rg: rg, start: day(5), end: day(6)})
		c := e.insert(t, bucketRow{start: day(5)})

		search := func(f usagebucket.Filter) []uuid.UUID {
			res, err := e.store.GlobalSearch(e.admin, usagebucket.SearchInput{Filter: f})
			if err != nil {
				t.Fatal(err)
			}
			return sorted(ids(res.Items))
		}
		check := func(name string, got []uuid.UUID, want ...uuid.UUID) {
			t.Helper()
			if !slices.Equal(got, sorted(want)) {
				t.Errorf("%s = %v, want %v", name, got, sorted(want))
			}
		}
		after, before := day(2), day(6)
		eq := day(5)
		check("id", search(usagebucket.Filter{ID: &query.UUIDFilter{Equals: &b}}), b)
		check("resource group", search(usagebucket.Filter{ResourceGroupID: &query.UUIDFilter{Equals: &rg}}), a, b)
		check("period_start after", search(usagebucket.Filter{PeriodStart: &query.TimeFilter{After: &after}}), b, c)
		check("period_start equals", search(usagebucket.Filter{PeriodStart: &query.TimeFilter{Equals: &eq}}), b, c)
		check("period_end before", search(usagebucket.Filter{PeriodEnd: &query.TimeFilter{Before: &before}}), a, c)
		check("and", search(usagebucket.Filter{And: []usagebucket.Filter{
			{ResourceGroupID: &query.UUIDFilter{Equals: &rg}}, {PeriodStart: &query.TimeFilter{After: &after}}}}), b)
		check("or", search(usagebucket.Filter{Or: []usagebucket.Filter{{ID: &query.UUIDFilter{Equals: &a}}, {ID: &query.UUIDFilter{Equals: &c}}}}), a, c)
		check("not", search(usagebucket.Filter{Not: []usagebucket.Filter{{ResourceGroupID: &query.UUIDFilter{Equals: &rg}}}}), c)
	})
}

func TestSearchFiltersByTheTargetOfTheKind(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		domain, project, user := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		hit := e.insert(t, bucketRow{domain: domain, project: project, user: user})
		e.insert(t, bucketRow{})
		filter := usagebucket.Filter{DomainID: &query.UUIDFilter{Equals: &domain}}
		switch e.kind {
		case usagebucket.KindDomain:
		case usagebucket.KindProject:
			filter.ProjectID = &query.UUIDFilter{Equals: &project}
		case usagebucket.KindUser:
			filter.ProjectID = &query.UUIDFilter{Equals: &project}
			filter.UserID = &query.UUIDFilter{Equals: &user}
		}
		res, err := e.store.GlobalSearch(e.admin, usagebucket.SearchInput{Filter: filter})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(ids(res.Items), []uuid.UUID{hit}) {
			t.Errorf("items = %v, want %v", ids(res.Items), hit)
		}
	})
}

func TestSearchRefusesAFilterOnAFieldTheKindLacks(t *testing.T) {
	for _, k := range []usagebucket.Kind{usagebucket.KindDomain, usagebucket.KindProject} {
		e := newEnv(t, k)
		id := uuid.Must(uuid.NewV7())
		f := usagebucket.Filter{UserID: &query.UUIDFilter{Equals: &id}}
		if k == usagebucket.KindProject {
			f = usagebucket.Filter{UserID: &query.UUIDFilter{Equals: &id}}
		}
		if _, err := e.store.GlobalSearch(e.admin, usagebucket.SearchInput{Filter: f}); err == nil {
			t.Errorf("%s: a user filter was accepted", k.Type())
		}
	}
}

func TestScopedSearchReadsTheResourceGroupsTheUserCanRead(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		rgA, rgB, rgC := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		a := e.insert(t, bucketRow{rg: rgA})
		b := e.insert(t, bucketRow{rg: rgB})
		e.insert(t, bucketRow{rg: rgC})
		e.grant[rgID(rgA).Runtime()] = rbac.PermissionRead
		e.grant[rgID(rgB).Runtime()] = rbac.PermissionRead

		res, err := e.store.ScopedSearch(e.user, []entity.ResourceGroupID{rgID(rgA), rgID(rgB)}, usagebucket.SearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 2 || !slices.Equal(sorted(ids(res.Items)), sorted([]uuid.UUID{a, b})) {
			t.Fatalf("items = %v total = %d", ids(res.Items), res.Total)
		}
		if _, err := e.store.ScopedSearch(e.user, []entity.ResourceGroupID{rgID(rgA), rgID(rgC)}, usagebucket.SearchInput{}); err == nil {
			t.Fatal("a user without READ on one of the resource groups read the buckets")
		}
		if _, err := e.store.ScopedSearch(e.admin, []entity.ResourceGroupID{rgID(rgC)}, usagebucket.SearchInput{}); err != nil {
			t.Fatalf("the global READ was refused: %v", err)
		}
	})
}

func TestScopedSearchValidatesTheScopes(t *testing.T) {
	e := newEnv(t, usagebucket.KindDomain)
	id := rgID(uuid.Must(uuid.NewV7()))
	for name, scopes := range map[string][]entity.ResourceGroupID{"none": nil, "twice": {id, id}} {
		if _, err := e.store.ScopedSearch(e.admin, scopes, usagebucket.SearchInput{}); err == nil {
			t.Errorf("%s: the scopes were accepted", name)
		}
	}
}

func TestBulkGetReadsTheBucketsOfTheResourceGroupsTheUserCanRead(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		rgA, rgB := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		readable := e.insert(t, bucketRow{rg: rgA, slots: map[string][2]string{"cpu": {"2", "4"}}})
		hidden := e.insert(t, bucketRow{rg: rgB})
		missing := uuid.Must(uuid.NewV7())
		e.grant[rgID(rgA).Runtime()] = rbac.PermissionRead

		res, err := e.store.BulkGet(e.user, []uuid.UUID{readable, hidden, missing})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Successes) != 1 || res.Successes[0].ID != readable || len(res.Successes[0].Slots) != 1 {
			t.Fatalf("successes = %+v", res.Successes)
		}
		failed := make([]uuid.UUID, len(res.Failed))
		for i, f := range res.Failed {
			failed[i] = f.ID
		}
		if !slices.Equal(sorted(failed), sorted([]uuid.UUID{hidden, missing})) {
			t.Errorf("failed = %v, want the hidden and the missing bucket", failed)
		}
		all, err := e.store.BulkGet(e.admin, []uuid.UUID{readable, hidden})
		if err != nil || len(all.Successes) != 2 {
			t.Fatalf("admin read = %+v, %v", all.Successes, err)
		}
	})
}

func TestAggregateCountsBucketsAndSumsTheSlotUsage(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		e.insert(t, bucketRow{start: day(1), slots: map[string][2]string{"cpu": {"10", "8"}, "mem": {"1", "4"}}})
		e.insert(t, bucketRow{start: day(1), slots: map[string][2]string{"cpu": {"5", "8"}}})
		e.insert(t, bucketRow{start: day(2), slots: map[string][2]string{"cpu": {"1.5", "8"}}})

		total, err := e.store.GlobalAggregate(e.admin, usagebucket.AggregateInput{})
		if err != nil {
			t.Fatal(err)
		}
		search, err := e.store.GlobalSearch(e.admin, usagebucket.SearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		if total.Total.Count != search.Total || total.Total.Count != 3 {
			t.Errorf("the count of the aggregate %d is not the total of the search %d", total.Total.Count, search.Total)
		}
		u := total.Total.Decimals[0]
		if u.Count != 4 || u.Sum == nil || string(*u.Sum) != "17.5" || string(*u.Min) != "1" || string(*u.Max) != "10" {
			t.Errorf("total usage = %+v", u)
		}

		groups, err := e.store.GlobalAggregate(e.admin, usagebucket.AggregateInput{
			GroupBy: []usagebucket.Group{{Field: usagebucket.GroupSlotName}},
			Order:   []query.Order[usagebucket.AggregatePart]{{Field: usagebucket.PartSlotName, Direction: query.Asc}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(groups.Groups) != 2 || *groups.Groups[0].Keys[0].Text != "cpu" || groups.Groups[0].Values.Count != 3 ||
			string(*groups.Groups[0].Values.Decimals[0].Sum) != "16.5" || *groups.Groups[1].Keys[0].Text != "mem" {
			t.Errorf("groups by slot = %+v", groups.Groups)
		}

		byDay, err := e.store.GlobalAggregate(e.admin, usagebucket.AggregateInput{
			GroupBy: []usagebucket.Group{{Field: usagebucket.GroupPeriodStart, Interval: query.Day, Timezone: "UTC"}},
			Order:   []query.Order[usagebucket.AggregatePart]{{Field: usagebucket.PartPeriodStart, Direction: query.Asc}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(byDay.Groups) != 2 || byDay.Groups[0].Values.Count != 2 || byDay.Groups[1].Values.Count != 1 ||
			!byDay.Groups[0].Keys[0].Time.Equal(day(1)) {
			t.Errorf("groups by day = %+v", byDay.Groups)
		}
	})
}

func TestAggregateNeedsTheGlobalReadAndAValidInput(t *testing.T) {
	e := newEnv(t, usagebucket.KindDomain)
	if _, err := e.store.GlobalAggregate(e.user, usagebucket.AggregateInput{}); err == nil {
		t.Error("a user without the global READ aggregated the buckets")
	}
	over := usagebucket.MaxLimit + 1
	if _, err := e.store.GlobalAggregate(e.admin, usagebucket.AggregateInput{Limit: &over}); err == nil {
		t.Error("a limit over the maximum was accepted")
	}
}

func TestOrdersUseAnIndex(t *testing.T) {
	eachKind(t, func(t *testing.T, e *env) {
		searchtest.CheckOrderIndexes(t, e.pool, usagebucketstore.SpecOf(e.store), usagebucketstore.OrderOf(e.store))
	})
}

func TestNewRequiresTheValuesOfTheEnv(t *testing.T) {
	full := pipeline.Env{
		Pools:     db.NewPools(nil, nil, nil, ""),
		Gate:      rbacstore.NewGate(rbacstore.NewReader(), rbacstore.Singletons{}),
		Positions: writepos.New(),
	}
	for name, drop := range map[string]func(*pipeline.Env){
		"Pools":     func(e *pipeline.Env) { e.Pools = nil },
		"Gate":      func(e *pipeline.Env) { e.Gate = nil },
		"Positions": func(e *pipeline.Env) { e.Positions = nil },
	} {
		env := full
		drop(&env)
		if _, err := usagebucketstore.New(usagebucket.KindUser, usagebucketstore.Deps{Pipeline: env}); err == nil || !strings.Contains(err.Error(), name+" is required") {
			t.Errorf("no %s: New = %v, want the error that it is required", name, err)
		}
	}
	if _, err := usagebucketstore.New(usagebucket.KindUser, usagebucketstore.Deps{Pipeline: full}); err != nil {
		t.Errorf("complete env: %v", err)
	}
}
