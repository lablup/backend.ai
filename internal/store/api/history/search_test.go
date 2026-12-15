package historystore_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	historystore "github.com/lablup/backend.ai/internal/store/api/history"
	"github.com/lablup/backend.ai/internal/store/common/plan"
)

// seedOrdered seeds n rows of one target, the first the oldest, one minute apart, and
// returns their ids newest first.
func seedOrdered(t *testing.T, e *env, target history.Target, n int) []uuid.UUID {
	t.Helper()
	var newest []uuid.UUID
	for i := range n {
		id := e.insert(t, row{target: target, at: ago(time.Hour - time.Duration(i)*time.Minute)})
		newest = append([]uuid.UUID{id}, newest...)
	}
	return newest
}

func domainTarget() history.Target {
	return history.Target{Type: typeDomain, ID: uuid.Must(uuid.NewV7())}
}

func TestGlobalSearchReadsEveryTargetNewestFirst(t *testing.T) {
	e := newEnv(t)
	a, b := domainTarget(), domainTarget()
	oldest := e.insert(t, row{target: a, at: ago(3 * time.Hour)})
	middle := e.insert(t, row{target: b, at: ago(2 * time.Hour)})
	newest := e.insert(t, row{target: a, at: ago(time.Hour)})

	page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ids(page), []uuid.UUID{newest, middle, oldest}; !slices.Equal(got, want) {
		t.Errorf("ids = %v, want %v", got, want)
	}
	if page.HasNext {
		t.Error("HasNext = true, want false")
	}
	first := page.Items[0].Record
	if first.TargetType != typeDomain || first.TargetID != a.ID || first.Category != history.CategoryState ||
		first.ToState != "deleted" || first.Result != history.ResultSuccess || first.Attempts != 1 {
		t.Errorf("record = %+v", first)
	}
}

func TestGlobalSearchDecision(t *testing.T) {
	e := newEnv(t)
	e.insert(t, row{target: domainTarget()})
	withGlobal := userCtx(rbac.User)
	e.grantGlobal(t, userOf(withGlobal), history.TypeOfRecord())
	withOtherGlobal := userCtx(rbac.User)
	e.grantGlobal(t, userOf(withOtherGlobal), typeDomain)

	cases := []struct {
		name    string
		ctx     context.Context
		allowed bool
	}{
		{"superadmin", e.admin, true},
		{"monitor reads", e.monitor, true},
		{"global read of the history records", withGlobal, true},
		{"global read of another type", withOtherGlobal, false},
		{"no role", e.user, false},
		{"no actor", t.Context(), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			page, err := e.store.GlobalCursorSearch(c.ctx, history.CursorSearchInput{})
			if c.allowed {
				if err != nil || len(page.Items) != 1 {
					t.Fatalf("GlobalSearch = %d items, %v; want 1 item", len(page.Items), err)
				}
				return
			}
			if err == nil {
				t.Fatal("GlobalSearch error = nil, want a refusal")
			}
		})
	}

	t.Run("a refusal has the code of the search", func(t *testing.T) {
		_, err := e.store.GlobalCursorSearch(e.user, history.CursorSearchInput{})
		wantCode(t, err, "transition-history_search_forbidden")
		_, err = e.store.GlobalCursorSearch(t.Context(), history.CursorSearchInput{})
		wantCode(t, err, "transition-history_search_unauthorized")
	})
}

func TestCursorReadsEachRecordOnce(t *testing.T) {
	e := newEnv(t)
	target := domainTarget()
	all := seedOrdered(t, e, target, 5)

	var got []uuid.UUID
	var after *string
	for pageNo := 1; ; pageNo++ {
		page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{After: after, Limit: new(2)})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, ids(page)...)
		if want := pageNo < 3; page.HasNext != want {
			t.Errorf("page %d HasNext = %v, want %v", pageNo, page.HasNext, want)
		}
		if !page.HasNext {
			break
		}
		after = &page.Items[len(page.Items)-1].Cursor
		if pageNo > 3 {
			t.Fatal("more than 3 pages")
		}
	}
	if !slices.Equal(got, all) {
		t.Errorf("records = %v, want %v", got, all)
	}

	t.Run("a record written during the read changes no later page", func(t *testing.T) {
		first, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Limit: new(2)})
		if err != nil {
			t.Fatal(err)
		}
		e.insert(t, row{target: target, at: ago(10 * time.Minute)}) // newer than the page
		next, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{After: &first.Items[1].Cursor, Limit: new(2)})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := ids(next), all[2:4]; !slices.Equal(got, want) {
			t.Errorf("next page = %v, want %v", got, want)
		}
	})

	t.Run("the cursor of an item is the position after it", func(t *testing.T) {
		page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Limit: new(1)})
		if err != nil {
			t.Fatal(err)
		}
		next, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{After: &page.Items[0].Cursor, Limit: new(1)})
		if err != nil {
			t.Fatal(err)
		}
		if len(next.Items) != 1 || next.Items[0].Record.ID == page.Items[0].Record.ID {
			t.Errorf("next = %v after %v", ids(next), ids(page))
		}
	})

	t.Run("the cursor past the last record gives an empty page", func(t *testing.T) {
		last, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Limit: new(100)})
		if err != nil {
			t.Fatal(err)
		}
		page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{After: &last.Items[len(last.Items)-1].Cursor})
		if err != nil || len(page.Items) != 0 || page.HasNext {
			t.Errorf("page = %+v, %v; want an empty page", page, err)
		}
	})
}

func TestCursorAndLimitRules(t *testing.T) {
	e := newEnv(t)
	seedOrdered(t, e, domainTarget(), 3)
	badCursor := "not-a-cursor"
	cases := []struct {
		name string
		in   history.CursorSearchInput
	}{
		{"a malformed cursor", history.CursorSearchInput{After: &badCursor}},
		{"limit zero", history.CursorSearchInput{Limit: new(0)}},
		{"limit over the maximum", history.CursorSearchInput{Limit: new(101)}},
		{"a negative limit", history.CursorSearchInput{Limit: new(-1)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.store.GlobalCursorSearch(e.admin, c.in)
			wantCode(t, err, "transition-history_search_bad-request")
		})
	}
	t.Run("no limit is the default page", func(t *testing.T) {
		seedOrdered(t, e, domainTarget(), query.DefaultLimit)
		page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{})
		if err != nil || len(page.Items) != query.DefaultLimit || !page.HasNext {
			t.Errorf("page = %d items, HasNext %v, %v", len(page.Items), page.HasNext, err)
		}
	})
}

func TestSettleWindowLeavesOutTheNewestRecords(t *testing.T) {
	cases := []struct {
		name   string
		opts   historystore.Options
		recent time.Duration // the age of the recent row
		want   int
	}{
		{"the default window leaves out a row of now", historystore.Options{}, time.Second, 1},
		{"a row older than the default window is read", historystore.Options{}, 30 * time.Second, 2},
		{"the window is an option of the store", historystore.Options{Settle: time.Hour}, 30 * time.Minute, 1},
		{"a row older than the configured window is read", historystore.Options{Settle: time.Minute}, 30 * time.Minute, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnvWith(t, nil, c.opts)
			target := domainTarget()
			e.insert(t, row{target: target, at: ago(2 * time.Hour)})
			e.insert(t, row{target: target, at: ago(c.recent)})
			page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Items) != c.want {
				t.Errorf("items = %d, want %d", len(page.Items), c.want)
			}
		})
	}
	t.Run("a negative window is rejected", func(t *testing.T) {
		e := newEnv(t)
		d := e.deps
		d.Options.Settle = -1
		if _, err := historystore.New(d); err == nil || !strings.Contains(err.Error(), "settle") {
			t.Errorf("New error = %v, want the settle window error", err)
		}
	})
}

func TestFilters(t *testing.T) {
	e := newEnv(t)
	a, b := domainTarget(), domainTarget()
	actor := uuid.Must(uuid.NewV7())
	other := uuid.Must(uuid.NewV7())
	request := e.insert(t, row{target: a, category: "desired_state", to: "purged", at: ago(6 * time.Hour), actor: &actor})
	deleted := e.insert(t, row{target: a, from: str("ready"), to: "deleted", at: ago(5 * time.Hour), actor: &actor})
	failed := e.insert(t, row{target: b, category: "state", from: str("deleted"), to: "purging", result: "failure", at: ago(4 * time.Hour)})
	second := e.insert(t, row{target: b, category: "desired_state", to: "ready", at: ago(3 * time.Hour), actor: &other})
	e.insert(t, row{target: b, to: "ready", at: ago(time.Second)}) // inside the settle window

	cat := func(vs ...history.Category) *query.EnumFilter[history.Category] {
		return &query.EnumFilter[history.Category]{In: vs}
	}
	catEq := func(v history.Category) *query.EnumFilter[history.Category] {
		return &query.EnumFilter[history.Category]{Equals: &v}
	}
	cases := []struct {
		name   string
		filter history.Filter
		want   []uuid.UUID // newest first
	}{
		{"no filter", history.Filter{}, []uuid.UUID{second, failed, deleted, request}},
		{"category equals desired_state returns only the desired_state rows", history.Filter{Category: catEq(history.CategoryDesiredState)}, []uuid.UUID{second, request}},
		{"category in", history.Filter{Category: cat(history.CategoryState)}, []uuid.UUID{failed, deleted}},
		{"category not in", history.Filter{Category: &query.EnumFilter[history.Category]{NotIn: []history.Category{history.CategoryState}}}, []uuid.UUID{second, request}},
		{"result failure", history.Filter{Result: &query.EnumFilter[history.Result]{Equals: new(history.ResultFailure)}}, []uuid.UUID{failed}},
		{"target type", history.Filter{TargetType: &query.StringFilter{Equals: new("domain")}}, []uuid.UUID{second, failed, deleted, request}},
		{"target type none", history.Filter{TargetType: &query.StringFilter{Equals: new("user")}}, nil},
		{"target id equals", history.Filter{TargetID: &query.UUIDFilter{Equals: &a.ID}}, []uuid.UUID{deleted, request}},
		{"target id not in", history.Filter{TargetID: &query.UUIDFilter{NotIn: []uuid.UUID{a.ID}}}, []uuid.UUID{second, failed}},
		{"to state prefix", history.Filter{ToState: &query.StringFilter{StartsWith: new("pur")}}, []uuid.UUID{failed, request}},
		{"from state equals", history.Filter{FromState: &query.StringFilter{Equals: new("ready")}}, []uuid.UUID{deleted}},
		{"to state in", history.Filter{ToState: &query.StringFilter{In: []string{"ready", "deleted"}}}, []uuid.UUID{second, deleted}},
		{"from state not equals keeps the NULL rows", history.Filter{FromState: &query.StringFilter{NotEquals: new("ready")}}, []uuid.UUID{second, failed, request}},
		{"from state not in keeps the NULL rows", history.Filter{FromState: &query.StringFilter{NotIn: []string{"ready", "deleted"}}}, []uuid.UUID{second, request}},
		{"actor id equals", history.Filter{ActorID: &query.UUIDFilter{Equals: &actor}}, []uuid.UUID{deleted, request}},
		{"actor id not equals leaves out a worker record", history.Filter{ActorID: &query.UUIDFilter{NotEquals: &actor}}, []uuid.UUID{second}},
		{"created after", history.Filter{CreatedAt: &query.TimeFilter{After: new(ago(4*time.Hour + time.Minute))}}, []uuid.UUID{second, failed}},
		{"conditions apply together", history.Filter{TargetID: &query.UUIDFilter{Equals: &b.ID}, Category: catEq(history.CategoryDesiredState)}, []uuid.UUID{second}},
		{"and", history.Filter{And: []history.Filter{{TargetID: &query.UUIDFilter{Equals: &a.ID}}, {Category: catEq(history.CategoryState)}}}, []uuid.UUID{deleted}},
		{"or", history.Filter{Or: []history.Filter{{Category: catEq(history.CategoryDesiredState)}, {Result: &query.EnumFilter[history.Result]{Equals: new(history.ResultFailure)}}}}, []uuid.UUID{second, failed, request}},
		{"not", history.Filter{Not: []history.Filter{{TargetID: &query.UUIDFilter{Equals: &a.ID}}}}, []uuid.UUID{second, failed}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Filter: c.filter})
			if err != nil {
				t.Fatal(err)
			}
			if got := ids(page); !slices.Equal(got, c.want) && (len(got) != 0 || len(c.want) != 0) {
				t.Errorf("ids = %v, want %v", got, c.want)
			}
		})
	}

	t.Run("a filter with no operator is rejected", func(t *testing.T) {
		for _, f := range []history.Filter{
			{Category: &query.EnumFilter[history.Category]{}},
			{ActorID: &query.UUIDFilter{}},
			{ActorType: &query.EnumFilter[history.ActorType]{}},
			{ToState: &query.StringFilter{}},
		} {
			_, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Filter: f})
			wantCode(t, err, "transition-history_search_bad-request")
		}
	})
}

func TestTheActorOfARecord(t *testing.T) {
	e := newEnv(t)
	target := domainTarget()
	user := uuid.Must(uuid.NewV7())
	byUser := e.insert(t, row{target: target, to: "deleted", at: ago(3 * time.Hour), actor: &user})
	byWorker := e.insert(t, row{target: target, to: "purging", at: ago(2 * time.Hour)})

	page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := ids(page), []uuid.UUID{byWorker, byUser}; !slices.Equal(got, want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	if r := page.Items[1].Record; r.ActorType != history.ActorUser || r.ActorID == nil || *r.ActorID != user {
		t.Errorf("actor of the user record = %s %v, want user %s", r.ActorType, r.ActorID, user)
	}
	if r := page.Items[0].Record; r.ActorType != history.ActorWorker || r.ActorID != nil {
		t.Errorf("actor of the worker record = %s %v, want worker and no id", r.ActorType, r.ActorID)
	}

	typeFilter := func(f query.EnumFilter[history.ActorType]) history.Filter {
		return history.Filter{ActorType: &f}
	}
	userType, workerType := history.ActorUser, history.ActorWorker
	cases := []struct {
		name   string
		filter history.Filter
		want   []uuid.UUID
	}{
		{"type equals worker returns only the worker rows", typeFilter(query.EnumFilter[history.ActorType]{Equals: &workerType}), []uuid.UUID{byWorker}},
		{"type equals user", typeFilter(query.EnumFilter[history.ActorType]{Equals: &userType}), []uuid.UUID{byUser}},
		{"type in both", typeFilter(query.EnumFilter[history.ActorType]{In: []history.ActorType{userType, workerType}}), []uuid.UUID{byWorker, byUser}},
		{"type not equals user", typeFilter(query.EnumFilter[history.ActorType]{NotEquals: &userType}), []uuid.UUID{byWorker}},
		{"actor id equals", history.Filter{ActorID: &query.UUIDFilter{Equals: &user}}, []uuid.UUID{byUser}},
		{"actor id not equals matches no worker row", history.Filter{ActorID: &query.UUIDFilter{NotEquals: new(uuid.Must(uuid.NewV7()))}}, []uuid.UUID{byUser}},
		{"actor id not in matches no worker row", history.Filter{ActorID: &query.UUIDFilter{NotIn: []uuid.UUID{uuid.Must(uuid.NewV7())}}}, []uuid.UUID{byUser}},
		{"type and id together", history.Filter{
			ActorType: &query.EnumFilter[history.ActorType]{Equals: &userType},
			ActorID:   &query.UUIDFilter{Equals: &user},
		}, []uuid.UUID{byUser}},
		{"worker type with an actor id", history.Filter{
			ActorType: &query.EnumFilter[history.ActorType]{Equals: &workerType},
			ActorID:   &query.UUIDFilter{Equals: &user},
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Filter: c.filter})
			if err != nil {
				t.Fatal(err)
			}
			if got := ids(page); !slices.Equal(got, c.want) && (len(got) != 0 || len(c.want) != 0) {
				t.Errorf("ids = %v, want %v", got, c.want)
			}
		})
	}
}

// The table rejects a worker row with an actor id and a user row with none, and a row with
// no actor type.
func TestTheActorColumnsOfARowAgree(t *testing.T) {
	e := newEnv(t)
	target := domainTarget()
	user := uuid.Must(uuid.NewV7())
	insert := func(actorType any, actorID any) error {
		_, err := e.pool.Exec(t.Context(), `INSERT INTO transition_history (target_type, target_id, category, to_state, actor_type, actor_id, result)
			VALUES ($1, $2, 'state', 'deleted', $3, $4, 'success')`, string(target.Type), target.ID, actorType, actorID)
		return err
	}
	for _, c := range []struct {
		name      string
		actorType any
		actorID   any
		wantErr   string
	}{
		{"a worker row has no id", "worker", nil, ""},
		{"a user row has an id", "user", user, ""},
		{"a worker row with an id", "worker", user, "ck_transition_history_actor_id"},
		{"a user row with no id", "user", nil, "ck_transition_history_actor_id"},
		{"a row with no actor type", nil, nil, "actor_type"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := insert(c.actorType, c.actorID)
			switch {
			case c.wantErr == "" && err != nil:
				t.Fatalf("insert: %v", err)
			case c.wantErr != "" && (err == nil || !strings.Contains(err.Error(), c.wantErr)):
				t.Fatalf("insert error = %v, want it to name %s", err, c.wantErr)
			}
		})
	}
}

func TestScopedSearchDecision(t *testing.T) {
	e := newEnv(t)
	owner := userCtx(rbac.User)
	mine, _ := e.target(t, userOf(owner))
	someoneElse := domainTarget()
	mineRecord := e.insert(t, row{target: mine})
	otherRecord := e.insert(t, row{target: someoneElse, at: ago(30 * time.Minute)})
	withGlobal := userCtx(rbac.User)
	e.grantGlobal(t, userOf(withGlobal), history.TypeOfRecord())

	read := func(ctx context.Context, target history.Target) ([]uuid.UUID, error) {
		page, err := e.store.ScopedCursorSearch(ctx, []history.Target{target}, history.CursorSearchInput{})
		return ids(page), err
	}
	want := func(t *testing.T, got []uuid.UUID, err error, wantIDs ...uuid.UUID) {
		t.Helper()
		if err != nil || !slices.Equal(got, wantIDs) {
			t.Errorf("records = %v, %v; want %v", got, err, wantIDs)
		}
	}

	t.Run("the owner reads the records of its target only", func(t *testing.T) {
		got, err := read(owner, mine)
		want(t, got, err, mineRecord)
	})
	t.Run("a superadmin reads any target", func(t *testing.T) {
		got, err := read(e.admin, someoneElse)
		want(t, got, err, otherRecord)
	})
	t.Run("a monitor reads any target", func(t *testing.T) {
		got, err := read(e.monitor, someoneElse)
		want(t, got, err, otherRecord)
	})
	t.Run("the global read of the records reads any target", func(t *testing.T) {
		got, err := read(withGlobal, someoneElse)
		want(t, got, err, otherRecord)
	})
	t.Run("a target the caller cannot read is the same InvalidInput as a target that is missing", func(t *testing.T) {
		_, err := read(owner, someoneElse)
		wantCode(t, err, "domain_search_bad-request")
		_, err = read(e.user, mine)
		wantCode(t, err, "domain_search_bad-request")
		_, err = read(owner, domainTarget())
		wantCode(t, err, "domain_search_bad-request")
	})
	t.Run("a target of another type is not the owner", func(t *testing.T) {
		wrong := history.Target{Type: "user", ID: mine.ID}
		_, err := read(owner, wrong)
		wantCode(t, err, "user_search_bad-request")
	})
	t.Run("the filter and the cursor apply inside the target", func(t *testing.T) {
		later := e.insert(t, row{target: mine, category: "desired_state", to: "purged", at: ago(20 * time.Minute)})
		page, err := e.store.ScopedCursorSearch(owner, []history.Target{mine}, history.CursorSearchInput{Limit: new(1)})
		if err != nil || !slices.Equal(ids(page), []uuid.UUID{later}) || !page.HasNext {
			t.Fatalf("first page = %v, HasNext %v, %v", ids(page), page.HasNext, err)
		}
		page, err = e.store.ScopedCursorSearch(owner, []history.Target{mine}, history.CursorSearchInput{After: &page.Items[0].Cursor})
		if err != nil || !slices.Equal(ids(page), []uuid.UUID{mineRecord}) {
			t.Errorf("second page = %v, %v; want the first record", ids(page), err)
		}
		req := history.CategoryDesiredState
		page, err = e.store.ScopedCursorSearch(owner, []history.Target{mine}, history.CursorSearchInput{Filter: history.Filter{Category: &query.EnumFilter[history.Category]{Equals: &req}}})
		if err != nil || !slices.Equal(ids(page), []uuid.UUID{later}) {
			t.Errorf("request records = %v, %v", ids(page), err)
		}
	})
	t.Run("a target needs a type and an id", func(t *testing.T) {
		_, err := read(e.admin, history.Target{ID: mine.ID})
		wantCode(t, err, "transition-history-target_search_bad-request")
		_, err = read(e.admin, history.Target{Type: typeDomain})
		wantCode(t, err, "transition-history-target_search_bad-request")
		_, err = read(e.admin, history.Target{Type: entity.Type(strings.Repeat("x", 65)), ID: mine.ID})
		wantCode(t, err, "transition-history-target_search_bad-request")
	})
}

func TestTheRecordsOfAPurgedTargetStayVisible(t *testing.T) {
	e := newEnv(t)
	owner := userCtx(rbac.User)
	target, node := e.target(t, userOf(owner))
	record := e.insert(t, row{target: target, category: "desired_state", to: "purged"})
	withGlobal := userCtx(rbac.User)
	e.grantGlobal(t, userOf(withGlobal), history.TypeOfRecord())

	read := func(ctx context.Context) ([]uuid.UUID, error) {
		page, err := e.store.ScopedCursorSearch(ctx, []history.Target{target}, history.CursorSearchInput{})
		return ids(page), err
	}
	if got, err := read(owner); err != nil || !slices.Equal(got, []uuid.UUID{record}) {
		t.Fatalf("owner before the purge = %v, %v", got, err)
	}

	e.purge(t, node)

	for name, ctx := range map[string]context.Context{"superadmin": e.admin, "monitor": e.monitor, "global read": withGlobal} {
		if got, err := read(ctx); err != nil || !slices.Equal(got, []uuid.UUID{record}) {
			t.Errorf("%s after the purge = %v, %v; want the record", name, got, err)
		}
	}
	for _, ctx := range []context.Context{owner, e.user} {
		_, err := read(ctx)
		wantCode(t, err, "domain_search_bad-request")
	}
	page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{})
	if err != nil || !slices.Equal(ids(page), []uuid.UUID{record}) {
		t.Errorf("global search after the purge = %v, %v", ids(page), err)
	}
}

func atPositions(ctx context.Context, user, permission uint64) context.Context {
	return requestctx.WithWritePositions(ctx, requestctx.WritePositions{User: user, Permission: permission})
}

func TestReadsAreStandbyReadsOnThePermissionPosition(t *testing.T) {
	standbyEnv := newEnv(t)
	onStandby := standbyEnv.insert(t, row{target: domainTarget()})
	e := newEnvWith(t, standbyEnv.pool, historystore.Options{})
	onPrimary := e.insert(t, row{target: domainTarget()})
	target := domainTarget()
	onStandbyOfTarget := standbyEnv.insert(t, row{target: target})

	searched := func(ctx context.Context) []uuid.UUID {
		page, err := e.store.GlobalCursorSearch(ctx, history.CursorSearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		return ids(page)
	}
	scoped := func(ctx context.Context) []uuid.UUID {
		page, err := e.store.ScopedCursorSearch(ctx, []history.Target{target}, history.CursorSearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		return ids(page)
	}

	t.Run("the standby serves a read that replayed the permission position", func(t *testing.T) {
		if got := searched(atPositions(e.admin, 100, 100)); !slices.Equal(got, []uuid.UUID{onStandby, onStandbyOfTarget}) && !slices.Equal(got, []uuid.UUID{onStandbyOfTarget, onStandby}) {
			t.Errorf("global search = %v, want the standby records", got)
		}
		if got := scoped(atPositions(e.admin, 100, 100)); !slices.Equal(got, []uuid.UUID{onStandbyOfTarget}) {
			t.Errorf("scoped search = %v, want the standby record", got)
		}
	})
	t.Run("the user position is not checked", func(t *testing.T) {
		if got := searched(atPositions(e.admin, 999, 100)); slices.Contains(got, onPrimary) {
			t.Errorf("global search behind the user position = %v, want the standby", got)
		}
	})
	t.Run("the primary serves a read behind the permission position", func(t *testing.T) {
		if got := searched(atPositions(e.admin, 100, 101)); !slices.Equal(got, []uuid.UUID{onPrimary}) {
			t.Errorf("global search = %v, want the primary record", got)
		}
		if got := scoped(atPositions(e.admin, 100, 101)); len(got) != 0 {
			t.Errorf("scoped search = %v, want the primary (no record of the target)", got)
		}
	})
	t.Run("the primary serves a read with no positions", func(t *testing.T) {
		if got := searched(e.admin); !slices.Equal(got, []uuid.UUID{onPrimary}) {
			t.Errorf("global search = %v, want the primary record", got)
		}
	})
}

// recorder keeps the statement of the last query and runs it.
type recorder struct {
	pgx.Tx
	sql  string
	args []any
}

func (r *recorder) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	r.sql, r.args = sql, args
	return r.Tx.Query(ctx, sql, args...)
}

// TestSearchUsesTheIndexesOfThePartitions plans the first page and a later page of both
// searches with sequential scans turned off: the order must come from an index of each
// partition (a merge of ordered scans, with no Sort above them). Sort and bitmap scans are
// turned off as well, so the check does not depend on the statistics of an empty table.
func TestSearchUsesTheIndexesOfThePartitions(t *testing.T) {
	e := newEnv(t)
	target := domainTarget()
	seedOrdered(t, e, target, 3)
	page, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Limit: new(1)})
	if err != nil {
		t.Fatal(err)
	}
	cursor := page.Items[0].Cursor

	cases := []struct {
		name   string
		in     history.CursorSearchInput
		target *history.Target
	}{
		{"admin first page", history.CursorSearchInput{Limit: new(10)}, nil},
		{"admin later page", history.CursorSearchInput{After: &cursor, Limit: new(10)}, nil},
		{"admin filtered by the category", history.CursorSearchInput{Filter: history.Filter{Category: &query.EnumFilter[history.Category]{Equals: new(history.CategoryState)}}}, nil},
		{"target first page", history.CursorSearchInput{Limit: new(10)}, &target},
		{"target later page", history.CursorSearchInput{After: &cursor, Limit: new(10)}, &target},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := t.Context()
			tx, err := e.pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(ctx) }()
			// With the three off, a Sort or a Seq Scan left in the plan means no index gives the order.
			for _, setting := range []string{"enable_seqscan", "enable_sort", "enable_bitmapscan"} {
				if _, err := tx.Exec(ctx, "SET LOCAL "+setting+" = off"); err != nil {
					t.Fatal(err)
				}
			}
			rec := &recorder{Tx: tx}
			if _, err := e.store.PageOn(ctx, rec, c.in, c.target); err != nil {
				t.Fatal(err)
			}
			var raw []byte
			if err := tx.QueryRow(ctx, "EXPLAIN (FORMAT JSON) "+rec.sql, rec.args...).Scan(&raw); err != nil {
				t.Fatalf("explain: %v\n%s", err, rec.sql)
			}
			seq, err := plan.SeqScans(raw)
			if err != nil {
				t.Fatal(err)
			}
			if len(seq) > 0 {
				t.Errorf("Seq Scan on %v:\n%s", seq, rec.sql)
			}
			if hasNode(t, raw, "Sort") {
				t.Errorf("the plan sorts the rows instead of reading them in index order:\n%s\n%s", rec.sql, raw)
			}
		})
	}
}

// hasNode reports whether a plan node of the type exists anywhere in the plan.
func hasNode(t *testing.T, raw []byte, nodeType string) bool {
	t.Helper()
	var plans []struct {
		Plan any `json:"Plan"`
	}
	if err := json.Unmarshal(raw, &plans); err != nil {
		t.Fatal(err)
	}
	var walk func(n any) bool
	walk = func(n any) bool {
		m, ok := n.(map[string]any)
		if !ok {
			return false
		}
		if m["Node Type"] == nodeType {
			return true
		}
		children, _ := m["Plans"].([]any)
		return slices.ContainsFunc(children, walk)
	}
	return len(plans) > 0 && walk(plans[0].Plan)
}

func TestSkippedRowsLeaveTheCursorsAndTheNextFlagOfTheFullRead(t *testing.T) {
	e := newEnv(t)
	seedOrdered(t, e, domainTarget(), 5)
	for _, limit := range []int{2, 5, 9} {
		full, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Limit: &limit})
		if err != nil {
			t.Fatal(err)
		}
		cursors, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Limit: &limit, Skip: query.Skip{Items: true}})
		if err != nil {
			t.Fatal(err)
		}
		if cursors.HasNext != full.HasNext || len(cursors.Items) != len(full.Items) {
			t.Fatalf("limit %d: next %v with %d items, want %v with %d", limit, cursors.HasNext, len(cursors.Items), full.HasNext, len(full.Items))
		}
		for i, it := range cursors.Items {
			if it.Cursor != full.Items[i].Cursor || !reflect.DeepEqual(it.Record, history.Record{}) {
				t.Errorf("limit %d item %d = %+v, want only the cursor %s", limit, i, it, full.Items[i].Cursor)
			}
		}
	}

	none, err := e.store.GlobalCursorSearch(e.admin, history.CursorSearchInput{Skip: query.Skip{Items: true, Cursors: true}})
	if err != nil {
		t.Fatal(err)
	}
	if len(none.Items) != 0 || none.HasNext {
		t.Errorf("page = %+v, want empty", none)
	}
}
