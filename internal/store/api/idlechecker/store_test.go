package idlecheckerstore_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	idlecheckerstore "github.com/lablup/backend.ai/internal/store/api/idlechecker"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"
)

func lifetime(name string) idlechecker.CreateInput {
	return idlechecker.CreateInput{
		Name: name, Type: idlechecker.TypeSessionLifetime, Settings: []byte(`{"max_lifetime_seconds": 3600}`),
		TargetSessionTypes: []string{idlechecker.SessionInteractive, idlechecker.SessionBatch}, InitialGracePeriodSeconds: 30,
	}
}

// preset inserts a session metric preset that declares the given labels.
func (e *env) preset(t *testing.T, target string, filter, group []string) entity.MetricPresetID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	// pgx sends a nil slice as NULL, and both label columns are NOT NULL.
	if filter == nil {
		filter = []string{}
	}
	if group == nil {
		group = []string{}
	}
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO metric_presets (id, name, metric_name, query_template, filter_labels, group_labels, target_type)
		VALUES ($1, 'p', 'm', 'avg(m{${{labels}}}) by (${{group_by}})', $2, $3, $4)`, id, filter, group, target); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.MetricPresetKind](id)
}

func (e *env) create(t *testing.T, name string) idlechecker.IdleChecker {
	t.Helper()
	v, err := e.store.Create(e.admin, lifetime(name))
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return v
}

func TestCreateGetUpdate(t *testing.T) {
	e := newEnv(t)
	created := e.create(t, "lifetime")
	if created.Type != idlechecker.TypeSessionLifetime || created.InitialGracePeriodSeconds != 30 ||
		len(created.TargetSessionTypes) != 2 || created.MetricPresetID != nil {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID || string(got.Settings.JSON()) == "" {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	desc := "d"
	updated, err := e.store.Update(e.admin, created.ID, idlechecker.UpdateInput{
		Name: patch.Set("renamed"), Description: patch.Set(desc), Settings: patch.Set([]byte(`{"max_lifetime_seconds": 60}`)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "renamed" || updated.Description == nil || *updated.Description != desc {
		t.Fatalf("updated = %+v", updated)
	}
	cleared, err := e.store.Update(e.admin, created.ID, idlechecker.UpdateInput{Description: patch.Null[string]()})
	if err != nil || cleared.Description != nil {
		t.Fatalf("a null description = %+v, %v", cleared, err)
	}
}

// A create whose settings do not fit the shape of the type is invalid input.
func TestCreateRefusesSettingsThatDoNotFitTheType(t *testing.T) {
	e := newEnv(t)
	for name, mutate := range map[string]func(*idlechecker.CreateInput){
		"a key of another type": func(in *idlechecker.CreateInput) { in.Settings = []byte(`{"max_network_inactivity_seconds": 1}`) },
		"a value below the min": func(in *idlechecker.CreateInput) { in.Settings = []byte(`{"max_lifetime_seconds": 0}`) },
		"not an object":         func(in *idlechecker.CreateInput) { in.Settings = []byte(`3`) },
		"an unknown type":       func(in *idlechecker.CreateInput) { in.Type = "no_such_type" },
		"a preset on a lifetime checker": func(in *idlechecker.CreateInput) {
			id := entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7()))
			in.MetricPresetID = &id
		},
		"a utilization checker without a preset": func(in *idlechecker.CreateInput) {
			in.Type, in.Settings = idlechecker.TypeUtilization, []byte(`{"max_underutilized_duration_seconds": 60, "threshold": "1"}`)
		},
	} {
		in := lifetime("bad")
		mutate(&in)
		if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: Create = %v, want InvalidInput", name, err)
		}
	}
	if _, err := e.store.Create(e.user, lifetime("by a user")); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("create by a user = %v, want Forbidden", err)
	}
}

func TestUtilizationNeedsASessionPresetThatDeclaresTheLabels(t *testing.T) {
	e := newEnv(t)
	utilization := func(settings string, preset entity.MetricPresetID) idlechecker.CreateInput {
		in := lifetime("utilization")
		in.Type, in.Settings, in.MetricPresetID = idlechecker.TypeUtilization, []byte(settings), &preset
		return in
	}
	const plain = `{"max_underutilized_duration_seconds": 60, "threshold": "1"}`
	const labelled = `{"max_underutilized_duration_seconds": 60, "threshold": "1", "filter_labels": [{"key": "b", "value": "1"}]}`
	session := e.preset(t, "session", []string{"a"}, nil)
	agent := e.preset(t, "agent", nil, nil)
	missing := entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7()))
	if v, err := e.store.Create(e.admin, utilization(plain, session)); err != nil || v.MetricPresetID == nil || *v.MetricPresetID != session {
		t.Fatalf("a utilization checker = %+v, %v", v, err)
	}
	for name, in := range map[string]idlechecker.CreateInput{
		"a filter label the preset does not declare": utilization(labelled, session),
		"an agent preset":              utilization(plain, agent),
		"a preset that does not exist": utilization(plain, missing),
	} {
		if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: Create = %v, want InvalidInput", name, err)
		}
	}
}

func TestUpdateChecksTheTypeAndTheSettingsTogether(t *testing.T) {
	e := newEnv(t)
	created := e.create(t, "lifetime")
	if _, err := e.store.Update(e.admin, created.ID, idlechecker.UpdateInput{Settings: patch.Set([]byte(`{"max_lifetime_seconds": 0}`))}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("bad settings = %v, want InvalidInput", err)
	}
	if _, err := e.store.Update(e.admin, created.ID, idlechecker.UpdateInput{Type: patch.Set(idlechecker.TypeNetworkTimeout)}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a type without settings = %v, want InvalidInput", err)
	}
	changed, err := e.store.Update(e.admin, created.ID, idlechecker.UpdateInput{
		Type: patch.Set(idlechecker.TypeNetworkTimeout), Settings: patch.Set([]byte(`{"max_network_inactivity_seconds": 60}`)),
	})
	if err != nil || changed.Type != idlechecker.TypeNetworkTimeout {
		t.Errorf("a new type = %+v, %v", changed, err)
	}
	if _, err := e.store.Update(e.admin, created.ID, idlechecker.UpdateInput{Name: patch.Set("x")}); err != nil {
		t.Errorf("a rename = %v", err)
	}
	if _, err := e.store.Update(e.user, created.ID, idlechecker.UpdateInput{Name: patch.Set("y")}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("update by a user = %v, want Forbidden", err)
	}
}

func pair(st idlechecker.ScopeType, scope uuid.UUID, c idlechecker.IdleChecker) idlechecker.Pair {
	return idlechecker.Pair{ScopeType: st, ScopeID: scope, IdleCheckerID: c.ID}
}

// An idle checker bound to a project is visible to a user of that project, and to nobody else,
// until the binding is removed.
func TestBoundToAProjectIsVisibleToItsUsers(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, "lifetime")
	project := e.scope(t, idlechecker.ScopeProject)
	member := e.memberOf(t, idlechecker.ScopeProject, project)
	outsider := e.memberOf(t, idlechecker.ScopeProject, e.scope(t, idlechecker.ScopeProject))

	if _, err := e.store.Get(member, c.ID); err == nil {
		t.Fatal("a member reads an idle checker that is not bound")
	}
	b, err := e.store.Link(e.admin, pair(idlechecker.ScopeProject, project, c), true)
	if err != nil || !b.Enabled || b.ScopeID != project {
		t.Fatalf("Link = %+v, %v", b, err)
	}
	if got, err := e.store.Get(member, c.ID); err != nil || got.ID != c.ID {
		t.Fatalf("Get by a member = %+v, %v", got, err)
	}
	if _, err := e.store.Get(outsider, c.ID); err == nil {
		t.Fatal("a user of another project reads the idle checker")
	}
	if _, err := e.store.Link(e.admin, pair(idlechecker.ScopeProject, project, c), true); !errors.Is(err, errcode.Conflict) {
		t.Errorf("a second link = %v, want Conflict", err)
	}
	if _, err := e.store.Link(e.user, pair(idlechecker.ScopeProject, project, c), true); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("link by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.Unlink(e.admin, pair(idlechecker.ScopeProject, project, c)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(member, c.ID); err == nil {
		t.Fatal("a member reads the idle checker after the unlink")
	}
	if _, err := e.store.Unlink(e.admin, pair(idlechecker.ScopeProject, project, c)); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a second unlink = %v, want NotFound", err)
	}
}

func TestLinkNeedsBothEnds(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, "lifetime")
	nowhere := uuid.Must(uuid.NewV7())
	if _, err := e.store.Link(e.admin, pair(idlechecker.ScopeDomain, nowhere, c), true); !errors.Is(err, errcode.NotFound) {
		t.Errorf("a scope that does not exist = %v, want NotFound", err)
	}
	ghost := c
	ghost.ID = entity.NewID[entity.IdleCheckerKind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Link(e.admin, pair(idlechecker.ScopeDomain, e.scope(t, idlechecker.ScopeDomain), ghost), true); !errors.Is(err, errcode.NotFound) {
		t.Errorf("an idle checker that does not exist = %v, want NotFound", err)
	}
}

func TestEnableAndDisable(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, "lifetime")
	rg := e.scope(t, idlechecker.ScopeResourceGroup)
	p := pair(idlechecker.ScopeResourceGroup, rg, c)
	if b, err := e.store.Link(e.admin, p, false); err != nil || b.Enabled {
		t.Fatalf("Link disabled = %+v, %v", b, err)
	}
	if b, err := e.store.Enable(e.admin, p); err != nil || !b.Enabled {
		t.Fatalf("Enable = %+v, %v", b, err)
	}
	if b, err := e.store.Disable(e.admin, p); err != nil || b.Enabled {
		t.Fatalf("Disable = %+v, %v", b, err)
	}
	if _, err := e.store.Enable(e.user, p); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("enable by a user = %v, want Forbidden", err)
	}
	other := pair(idlechecker.ScopeResourceGroup, e.scope(t, idlechecker.ScopeResourceGroup), c)
	if _, err := e.store.Enable(e.admin, other); !errors.Is(err, errcode.NotFound) {
		t.Errorf("enable of a pair that is not bound = %v, want NotFound", err)
	}
}

func TestPartialBulkBindings(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, "lifetime")
	d1, d2 := e.scope(t, idlechecker.ScopeDomain), e.scope(t, idlechecker.ScopeDomain)
	for _, d := range []uuid.UUID{d1, d2} {
		if _, err := e.store.Link(e.admin, pair(idlechecker.ScopeDomain, d, c), true); err != nil {
			t.Fatal(err)
		}
	}
	unbound := pair(idlechecker.ScopeDomain, e.scope(t, idlechecker.ScopeDomain), c)
	pairs := []idlechecker.Pair{pair(idlechecker.ScopeDomain, d1, c), pair(idlechecker.ScopeDomain, d2, c), unbound}
	res, err := e.store.PartialBulkDisable(e.admin, idlechecker.ScopeDomain, pairs)
	if err != nil || len(res.Successes) != 2 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("PartialBulkDisable = %+v, %v", res, err)
	}
	res, err = e.store.PartialBulkEnable(e.admin, idlechecker.ScopeDomain, pairs[:2])
	if err != nil || len(res.Successes) != 2 {
		t.Fatalf("PartialBulkEnable = %+v, %v", res, err)
	}
	res, err = e.store.PartialBulkUnlink(e.admin, idlechecker.ScopeDomain, pairs[:2])
	if err != nil || len(res.Successes) != 2 {
		t.Fatalf("PartialBulkUnlink = %+v, %v", res, err)
	}
	if _, err := e.store.PartialBulkUnlink(e.admin, idlechecker.ScopeProject, pairs[:1]); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a pair of another scope type = %v, want InvalidInput", err)
	}
	res, err = e.store.PartialBulkUnlink(e.user, idlechecker.ScopeDomain, pairs[:1])
	if err != nil || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.Forbidden) {
		t.Errorf("bulk unlink by a user = %+v, %v", res, err)
	}
}

func count(t *testing.T, e *env, table string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(t.Context(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Purging an idle checker that has bindings also deletes the bindings and the checks of its
// sessions.
func TestPurgeDeletesTheBindingsAndTheChecks(t *testing.T) {
	e := newEnv(t)
	c := e.create(t, "lifetime")
	keep := e.create(t, "keep")
	project, user := e.scope(t, idlechecker.ScopeProject), e.scope(t, idlechecker.ScopeUser)
	for _, p := range []idlechecker.Pair{pair(idlechecker.ScopeProject, project, c), pair(idlechecker.ScopeUser, user, c), pair(idlechecker.ScopeUser, user, keep)} {
		if _, err := e.store.Link(e.admin, p, true); err != nil {
			t.Fatal(err)
		}
	}
	session := e.session(t)
	if _, err := e.pool.Exec(t.Context(), `ALTER TABLE session_idle_checks DROP CONSTRAINT IF EXISTS fk_session_idle_checks_manually_triggered_by`); err != nil {
		t.Fatal(err)
	}
	if res, err := e.store.ExcludeSessions(e.admin, []idlechecker.SessionPair{{SessionID: session, IdleCheckerID: c.ID}}); err != nil || len(res.Successes) != 1 {
		t.Fatalf("ExcludeSessions = %+v, %v", res, err)
	}
	if got := count(t, e, "idle_checker_bindings"); got != 3 {
		t.Fatalf("bindings before the purge = %d", got)
	}
	if _, err := e.store.Purge(e.user, c.ID); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("purge by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.Purge(e.admin, c.ID); err != nil {
		t.Fatal(err)
	}
	if got := count(t, e, "idle_checker_bindings"); got != 1 {
		t.Errorf("bindings after the purge = %d, want the one of the other checker", got)
	}
	if got := count(t, e, "session_idle_checks"); got != 0 {
		t.Errorf("session checks after the purge = %d, want 0", got)
	}
	if _, err := e.store.Get(e.admin, c.ID); !errors.Is(err, errcode.NotFound) {
		t.Errorf("Get after the purge = %v, want NotFound", err)
	}
	res, err := e.store.PartialBulkPurge(e.admin, []entity.IdleCheckerID{keep.ID, c.ID})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Fatalf("PartialBulkPurge = %+v, %v", res, err)
	}
	if got := count(t, e, "idle_checker_bindings"); got != 0 {
		t.Errorf("bindings after the bulk purge = %d, want 0", got)
	}
}

func TestListUnderScopes(t *testing.T) {
	e := newEnv(t)
	a, b := e.create(t, "a"), e.create(t, "b")
	project, other := e.scope(t, idlechecker.ScopeProject), e.scope(t, idlechecker.ScopeProject)
	for _, p := range []idlechecker.Pair{pair(idlechecker.ScopeProject, project, a), pair(idlechecker.ScopeProject, project, b), pair(idlechecker.ScopeProject, other, a)} {
		if _, err := e.store.Link(e.admin, p, true); err != nil {
			t.Fatal(err)
		}
	}
	member := e.memberOf(t, idlechecker.ScopeProject, project)
	in := idlechecker.ScopeListInput{ScopeType: idlechecker.ScopeProject, Scopes: []uuid.UUID{project, other}}
	lists, err := e.store.ListUnderScopes(e.admin, in)
	if err != nil || len(lists) != 2 || len(lists[0].Page.Items) != 2 || len(lists[1].Page.Items) != 1 {
		t.Fatalf("by an admin = %+v, %v", lists, err)
	}
	lists, err = e.store.ListUnderScopes(member, in)
	if err != nil || len(lists) != 2 || len(lists[0].Page.Items) != 2 || len(lists[1].Page.Items) != 0 {
		t.Fatalf("by a member = %+v, %v: the other project is empty, not an error", lists, err)
	}
	in.Filter = idlechecker.BindingFilter{Enabled: new(false)}
	lists, err = e.store.ListUnderScopes(e.admin, in)
	if err != nil || len(lists[0].Page.Items) != 0 {
		t.Fatalf("disabled bindings = %+v, %v", lists, err)
	}
}

func TestExcludeAndIncludeSessions(t *testing.T) {
	e := newEnv(t)
	if _, err := e.pool.Exec(t.Context(), `ALTER TABLE session_idle_checks DROP CONSTRAINT IF EXISTS fk_session_idle_checks_manually_triggered_by`); err != nil {
		t.Fatal(err)
	}
	c := e.create(t, "lifetime")
	session := e.session(t)
	p := idlechecker.SessionPair{SessionID: session, IdleCheckerID: c.ID}
	res, err := e.store.ExcludeSessions(e.admin, []idlechecker.SessionPair{p})
	if err != nil || len(res.Successes) != 1 {
		t.Fatalf("ExcludeSessions = %+v, %v", res, err)
	}
	if got := res.Successes[0]; got.LastStatus != idlechecker.PhaseExcluded || !got.IsManual || got.ManuallyTriggeredBy == nil || got.ExpireAt != nil {
		t.Fatalf("excluded check = %+v", got)
	}
	res, err = e.store.IncludeSessions(e.admin, []idlechecker.SessionPair{p})
	if err != nil || len(res.Successes) != 1 || res.Successes[0].LastStatus != idlechecker.PhaseNotChecked {
		t.Fatalf("IncludeSessions = %+v, %v", res, err)
	}
	lists, err := e.store.ListSessionChecks(e.admin, idlechecker.SessionCheckListInput{Sessions: []entity.SessionID{session}})
	if err != nil || len(lists.Successes) != 1 || len(lists.Successes[0].Page.Items) != 1 {
		t.Fatalf("ListSessionChecks = %+v, %v", lists, err)
	}
	missing := idlechecker.SessionPair{SessionID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), IdleCheckerID: c.ID}
	res, err = e.store.ExcludeSessions(e.admin, []idlechecker.SessionPair{missing})
	if err != nil || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.NotFound) {
		t.Fatalf("a session that does not exist = %+v, %v", res, err)
	}
	res, err = e.store.ExcludeSessions(e.user, []idlechecker.SessionPair{p})
	if err != nil || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.Forbidden) {
		t.Fatalf("exclude by a user = %+v, %v", res, err)
	}
}

func TestTypesListsTheRegisteredKinds(t *testing.T) {
	e := newEnv(t)
	kinds, err := e.store.Types(e.user)
	if err != nil || len(kinds) != 3 {
		t.Fatalf("Types = %+v, %v", kinds, err)
	}
}

func TestGlobalSearch(t *testing.T) {
	e := newEnv(t)
	e.create(t, "alpha")
	e.create(t, "beta")
	name := "alpha"
	res, err := e.store.GlobalSearch(e.admin, idlechecker.SearchInput{Filter: idlechecker.Filter{Name: &query.StringFilter{Equals: &name}}})
	if err != nil || len(res.Items) != 1 || res.Total != 1 {
		t.Fatalf("GlobalSearch = %+v, %v", res, err)
	}
	if _, err := e.store.GlobalSearch(e.user, idlechecker.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("search by a user = %v, want Forbidden", err)
	}
}

func TestOrderFieldsAreIndexed(t *testing.T) {
	e := newEnv(t)
	spec, orders := idlecheckerstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
	bindingSpec, bindingOrders := idlecheckerstore.BindingSpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, bindingSpec, bindingOrders)
}

func TestCheckersComeInTheOrderOfTheirFields(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{"b", "c", "a"} {
		e.create(t, "ord-"+n)
	}
	prefix := "ord-"
	byName := func(dir query.Direction) []string {
		res, err := e.store.GlobalSearch(e.admin, idlechecker.SearchInput{
			Filter: idlechecker.Filter{Name: &query.StringFilter{StartsWith: &prefix}},
			Order:  []query.Order[idlechecker.OrderField]{{Field: idlechecker.OrderName, Direction: dir}},
		})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range res.Items {
			out = append(out, c.Name)
		}
		return out
	}
	if got := byName(query.Asc); !slices.Equal(got, []string{"ord-a", "ord-b", "ord-c"}) {
		t.Errorf("by name ascending = %v", got)
	}
	if got := byName(query.Desc); !slices.Equal(got, []string{"ord-c", "ord-b", "ord-a"}) {
		t.Errorf("by name descending = %v", got)
	}
	// Created in the order b, c, a.
	res, err := e.store.GlobalSearch(e.admin, idlechecker.SearchInput{
		Filter: idlechecker.Filter{Name: &query.StringFilter{StartsWith: &prefix}},
		Order:  []query.Order[idlechecker.OrderField]{{Field: idlechecker.OrderCreatedAt, Direction: query.Asc}},
	})
	if err != nil || len(res.Items) != 3 || res.Items[0].Name != "ord-b" || res.Items[2].Name != "ord-a" {
		t.Errorf("by created_at ascending = %+v, %v", res, err)
	}
}

func TestBindingsComeInTheOrderTheyWereCreated(t *testing.T) {
	e := newEnv(t)
	project := e.scope(t, idlechecker.ScopeProject)
	checkers := []idlechecker.IdleChecker{e.create(t, "x"), e.create(t, "y"), e.create(t, "z")}
	for _, c := range checkers {
		if _, err := e.store.Link(e.admin, pair(idlechecker.ScopeProject, project, c), true); err != nil {
			t.Fatal(err)
		}
	}
	for dir, want := range map[query.Direction][]entity.IdleCheckerID{
		query.Asc:  {checkers[0].ID, checkers[1].ID, checkers[2].ID},
		query.Desc: {checkers[2].ID, checkers[1].ID, checkers[0].ID},
	} {
		lists, err := e.store.ListUnderScopes(e.admin, idlechecker.ScopeListInput{
			ScopeType: idlechecker.ScopeProject, Scopes: []uuid.UUID{project},
			Order: []query.Order[idlechecker.BindingOrderField]{{Field: idlechecker.BindingOrderCreatedAt, Direction: dir}},
		})
		if err != nil || len(lists) != 1 || len(lists[0].Page.Items) != len(want) {
			t.Fatalf("direction %d: %+v, %v", dir, lists, err)
		}
		for i, id := range want {
			if lists[0].Page.Items[i].IdleCheckerID != id {
				t.Errorf("direction %d: item %d = %v, want %v", dir, i, lists[0].Page.Items[i].IdleCheckerID, id)
			}
		}
	}
}
