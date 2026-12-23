package metricpresetstore_test

import (
	"context"
	"errors"
	"math"
	"testing"

	metricpresetstore "github.com/lablup/backend.ai/internal/store/api/metricpreset"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

func template() metricpreset.CreateInput {
	return metricpreset.CreateInput{
		Name: "cpu", MetricName: "cpu_util", QueryTemplate: "avg(m)",
		FilterLabels: []string{"backendai_agent_id"}, GroupLabels: []string{},
	}
}

func (e *env) category(t *testing.T, name string) entity.MetricPresetCategoryID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	if _, err := e.pool.Exec(t.Context(), `INSERT INTO metric_preset_categories (id, name) VALUES ($1, $2)`, id, name); err != nil {
		t.Fatal(err)
	}
	return entity.NewID[entity.MetricPresetCategoryKind](id)
}

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	category := e.category(t, "vllm")
	in := template()
	target, window, rank := metricpreset.TargetSession, "5m", 3
	in.TargetType, in.TimeWindow, in.Rank, in.CategoryID = &target, &window, &rank, &category
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if created.Rank != 3 || created.TargetType == nil || *created.TargetType != target || created.CategoryID == nil ||
		*created.CategoryID != category || created.TimeWindow == nil || len(created.FilterLabels) != 1 || created.GroupLabels == nil {
		t.Fatalf("created = %+v", created)
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil || got.ID != created.ID {
		t.Fatalf("Get = %+v, %v", got, err)
	}
	updated, err := e.store.Update(e.admin, created.ID, metricpreset.UpdateInput{
		Name: patch.Set("cpu2"), Description: patch.Set("d"), CategoryID: patch.Null[entity.MetricPresetCategoryID](),
		TimeWindow: patch.Null[string](), GroupLabels: patch.Set([]string{"backendai_user_id"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "cpu2" || updated.CategoryID != nil || updated.TimeWindow != nil || updated.Description == nil ||
		len(updated.GroupLabels) != 1 || updated.Rank != 3 || !updated.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

// Every signed-in user reads a preset; only a superadmin writes one.
func TestSignedInReadsAndSuperadminWrites(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, template())
	if err != nil {
		t.Fatal(err)
	}
	missing := entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7()))
	for _, ctx := range []context.Context{e.user, e.monitor} {
		if got, err := e.store.Get(ctx, created.ID); err != nil || got.ID != created.ID {
			t.Fatalf("Get = %+v, %v", got, err)
		}
		res, err := e.store.BulkGet(ctx, []entity.MetricPresetID{created.ID, missing})
		if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 || !errors.Is(res.Failed[0].Err, errcode.NotFound) {
			t.Fatalf("BulkGet = %+v, %v", res, err)
		}
		if _, err := e.store.Create(ctx, template()); !errors.Is(err, errcode.Forbidden) {
			t.Fatalf("Create = %v, want Forbidden", err)
		}
		if _, err := e.store.Update(ctx, created.ID, metricpreset.UpdateInput{Rank: patch.Set(1)}); !errors.Is(err, errcode.Forbidden) {
			t.Fatalf("Update = %v, want Forbidden", err)
		}
		if _, err := e.store.Purge(ctx, created.ID); !errors.Is(err, errcode.Forbidden) {
			t.Fatalf("Purge = %v, want Forbidden", err)
		}
	}
}

func TestNameMayRepeat(t *testing.T) {
	e := newEnv(t)
	for range 2 {
		if _, err := e.store.Create(e.admin, template()); err != nil {
			t.Fatalf("a repeated name was refused: %v", err)
		}
	}
}

func TestCreateRefusesWhatTheRulesRefuse(t *testing.T) {
	e := newEnv(t)
	bad := template()
	bad.QueryTemplate = "m{${{labels}}}"
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an old template = %v, want InvalidInput", err)
	}
	bad.QueryTemplate = "m{"
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a text that is not PromQL = %v, want InvalidInput", err)
	}
	missing := entity.NewID[entity.MetricPresetCategoryKind](uuid.Must(uuid.NewV7()))
	bad = template()
	bad.CategoryID = &missing
	if _, err := e.store.Create(e.admin, bad); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a category that does not exist = %v, want InvalidInput", err)
	}
	if _, err := e.store.Create(e.user, template()); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
}

func TestTargetTypeIsFixedWhileInUse(t *testing.T) {
	e := newEnv(t)
	in := template()
	session := metricpreset.TargetSession
	in.TargetType = &session
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	same, err := e.store.Update(e.admin, created.ID, metricpreset.UpdateInput{TargetType: patch.Set(metricpreset.TargetSession)})
	if err != nil || same.TargetType == nil || *same.TargetType != session {
		t.Fatalf("the same target type = %+v, %v", same, err)
	}
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO idle_checkers (name, target_session_types, type, settings, metric_preset_id) VALUES ('c', '{}', 'utilization', '{}', $1)`, created.ID.UUID()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, created.ID, metricpreset.UpdateInput{TargetType: patch.Set(metricpreset.TargetAgent)}); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a changed target type while in use = %v, want Conflict", err)
	}
	if _, err := e.store.Purge(e.admin, created.ID); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a purge while in use = %v, want Conflict", err)
	}
}

func TestSearchPublicAndList(t *testing.T) {
	e := newEnv(t)
	category := e.category(t, "gpu")
	other := e.category(t, "cpu")
	for i, name := range []string{"b", "a", "c"} {
		in := template()
		in.Name = name
		rank := 10 - i
		in.Rank = &rank
		in.CategoryID = &category
		if _, err := e.store.Create(e.admin, in); err != nil {
			t.Fatal(err)
		}
	}
	res, err := e.store.PublicSearch(e.user, metricpreset.SearchInput{Filter: metricpreset.Filter{Name: stringEq("a")}})
	if err != nil || len(res.Items) != 1 || res.Items[0].Name != "a" {
		t.Fatalf("PublicSearch by a reader = %+v, %v", res, err)
	}
	byCategory, err := e.store.PublicSearch(e.user, metricpreset.SearchInput{Filter: metricpreset.Filter{CategoryID: &query.UUIDFilter{Equals: ptr(category.UUID())}}})
	if err != nil || len(byCategory.Items) != 3 {
		t.Fatalf("PublicSearch by category = %+v, %v", byCategory, err)
	}
	if _, err := e.store.PublicSearch(t.Context(), metricpreset.SearchInput{}); err == nil {
		t.Fatal("a search with no actor was not refused")
	}
	if _, err := e.store.GlobalSearch(e.user, metricpreset.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
	lists, err := e.store.ListByCategory(e.user, metricpreset.CategoryListInput{Categories: []entity.MetricPresetCategoryID{category, other}})
	if err != nil || len(lists) != 2 {
		t.Fatalf("ListByCategory = %+v, %v", lists, err)
	}
	var names []string
	for _, l := range lists {
		if l.CategoryID == category {
			for _, p := range l.Page.Items {
				names = append(names, p.Name)
			}
		} else if len(l.Page.Items) != 0 {
			t.Fatalf("the empty category has %d presets", len(l.Page.Items))
		}
	}
	if len(names) != 3 || names[0] != "c" || names[2] != "b" {
		t.Fatalf("the presets of the category in rank order = %v, want c a b", names)
	}
}

func TestBulk(t *testing.T) {
	e := newEnv(t)
	ids := make([]entity.MetricPresetID, 0, 2)
	for _, n := range []string{"a", "b"} {
		in := template()
		in.Name = n
		v, err := e.store.Create(e.admin, in)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, v.ID)
	}
	res, err := e.store.PartialBulkUpdate(e.admin, []metricpreset.UpdateItem{
		{ID: ids[0], Input: metricpreset.UpdateInput{Rank: patch.Set(7)}},
		{ID: ids[1], Input: metricpreset.UpdateInput{QueryTemplate: patch.Set("m{${{labels}}}")}},
	})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 || res.Successes[0].Rank != 7 {
		t.Fatalf("PartialBulkUpdate = %+v, %v", res, err)
	}
	if _, err := e.store.PartialBulkPurge(e.admin, []entity.MetricPresetID{ids[0], ids[0]}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a repeated id = %v, want InvalidInput", err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, ids)
	if err != nil || len(purged.Successes) != 2 {
		t.Fatalf("PartialBulkPurge = %+v, %v", purged, err)
	}
}

func TestRankOutOfRangeIsInvalid(t *testing.T) {
	e := newEnv(t)
	in := template()
	huge := math.MaxInt32 + 1
	in.Rank = &huge
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("create with rank %d = %v, want InvalidInput", huge, err)
	}
}

// An agent preset takes no session label, on create and on update, whichever of the target
// type and the labels the update changes.
func TestAgentPresetTakesNoSessionLabel(t *testing.T) {
	e := newEnv(t)
	agent := metricpreset.TargetAgent
	in := template()
	in.TargetType, in.FilterLabels = &agent, []string{"backendai_session_id"}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("create = %v, want InvalidInput", err)
	}
	session := metricpreset.TargetSession
	in.TargetType = &session
	created, err := e.store.Create(e.admin, in)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, created.ID, metricpreset.UpdateInput{TargetType: patch.Set(agent)}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("update of the target type = %v, want InvalidInput", err)
	}
	if _, err := e.store.Update(e.admin, created.ID, metricpreset.UpdateInput{
		TargetType: patch.Set(agent), FilterLabels: patch.Set([]string{"backendai_agent_id"}),
	}); err != nil {
		t.Fatalf("update of the target type and the labels = %v", err)
	}
	if _, err := e.store.Update(e.admin, created.ID, metricpreset.UpdateInput{GroupLabels: patch.Set([]string{"backendai_user_id"})}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("update of the group labels = %v, want InvalidInput", err)
	}
}

func ptr[T any](v T) *T { return &v }

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := metricpresetstore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}

func TestNotConditionsOnTheCategoryMatchThePresetsWithNone(t *testing.T) {
	e := newEnv(t)
	category := e.category(t, "gpu")
	none, err := e.store.Create(e.admin, template())
	if err != nil {
		t.Fatal(err)
	}
	in := template()
	in.CategoryID = &category
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	other := uuid.Must(uuid.NewV7())
	for label, f := range map[string]query.UUIDFilter{
		"notEquals": {NotEquals: &other},
		"notIn":     {NotIn: []uuid.UUID{other}},
	} {
		res, err := e.store.GlobalSearch(e.admin, metricpreset.SearchInput{Filter: metricpreset.Filter{CategoryID: &f}})
		if err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		found := false
		for _, p := range res.Items {
			found = found || p.ID == none.ID
		}
		if !found {
			t.Errorf("%s: the search left out the preset with no category", label)
		}
	}
}
