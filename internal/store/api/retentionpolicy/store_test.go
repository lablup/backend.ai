package retentionpolicystore_test

import (
	"errors"
	"math"
	"testing"

	retentionpolicystore "github.com/lablup/backend.ai/internal/store/api/retentionpolicy"
	"github.com/lablup/backend.ai/internal/store/api/search/searchtest"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/retentionpolicy"
)

func intp(n int) *int { return &n }

func boolp(b bool) *bool { return &b }

func TestCreateGetUpdatePurge(t *testing.T) {
	e := newEnv(t)
	created, err := e.store.Create(e.admin, retentionpolicy.CreateInput{Category: retentionpolicy.CategoryLogs, RetentionPeriodDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	if created.Category != retentionpolicy.CategoryLogs || created.RetentionPeriodDays != 30 || !created.Enabled || created.LastSweptAt != nil {
		t.Fatalf("created = %+v", created)
	}
	updated, err := e.store.Update(e.admin, created.ID, retentionpolicy.UpdateInput{RetentionPeriodDays: intp(90), Enabled: boolp(false)})
	if err != nil {
		t.Fatal(err)
	}
	if updated.RetentionPeriodDays != 90 || updated.Enabled || updated.Category != created.Category {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := e.store.Purge(e.admin, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.admin, created.ID); !errors.Is(err, errcode.NotFound) {
		t.Fatalf("Get after the purge = %v, want NotFound", err)
	}
}

func TestSecondPolicyOfACategoryConflicts(t *testing.T) {
	e := newEnv(t)
	in := retentionpolicy.CreateInput{Category: retentionpolicy.CategorySessions, RetentionPeriodDays: 7}
	if _, err := e.store.Create(e.admin, in); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.Conflict) {
		t.Fatalf("a second policy of the category = %v, want Conflict", err)
	}
}

func TestPeriodUnderOneDayIsInvalid(t *testing.T) {
	e := newEnv(t)
	if _, err := e.store.Create(e.admin, retentionpolicy.CreateInput{Category: retentionpolicy.CategoryLogin, RetentionPeriodDays: 0}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("0 days = %v, want InvalidInput", err)
	}
}

func TestPeriodOverInt32IsInvalid(t *testing.T) {
	e := newEnv(t)
	huge := math.MaxInt32 + 1
	if _, err := e.store.Create(e.admin, retentionpolicy.CreateInput{Category: retentionpolicy.CategoryLogin, RetentionPeriodDays: huge}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("create with %d days = %v, want InvalidInput", huge, err)
	}
	p, err := e.store.Create(e.admin, retentionpolicy.CreateInput{Category: retentionpolicy.CategoryLogin, RetentionPeriodDays: 30})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Update(e.admin, p.ID, retentionpolicy.UpdateInput{RetentionPeriodDays: &huge}); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("update with %d days = %v, want InvalidInput", huge, err)
	}
}

func TestUserIsRefused(t *testing.T) {
	e := newEnv(t)
	in := retentionpolicy.CreateInput{Category: retentionpolicy.CategoryLogs, RetentionPeriodDays: 1}
	if _, err := e.store.Create(e.user, in); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("create by a user = %v, want Forbidden", err)
	}
	if _, err := e.store.GlobalSearch(e.user, retentionpolicy.SearchInput{}); !errors.Is(err, errcode.Forbidden) {
		t.Fatalf("global search by a user = %v, want Forbidden", err)
	}
}

func TestSearchBulkUpdateAndPurge(t *testing.T) {
	e := newEnv(t)
	var made []retentionpolicy.Policy
	for _, c := range []retentionpolicy.Category{retentionpolicy.CategoryLogs, retentionpolicy.CategoryLogin} {
		v, err := e.store.Create(e.admin, retentionpolicy.CreateInput{Category: c, RetentionPeriodDays: 10})
		if err != nil {
			t.Fatal(err)
		}
		made = append(made, v)
	}
	logs := retentionpolicy.CategoryLogs
	res, err := e.store.GlobalSearch(e.admin, retentionpolicy.SearchInput{
		Filter: retentionpolicy.Filter{Category: &query.EnumFilter[retentionpolicy.Category]{Equals: &logs}},
	})
	if err != nil || res.Total != 1 || res.Items[0].ID != made[0].ID {
		t.Fatalf("search = %+v, %v", res, err)
	}
	upd, err := e.store.PartialBulkUpdate(e.admin, []retentionpolicy.UpdateItem{
		{ID: made[0].ID, Input: retentionpolicy.UpdateInput{Enabled: boolp(false)}},
		{ID: made[1].ID, Input: retentionpolicy.UpdateInput{RetentionPeriodDays: intp(20)}},
	})
	if err != nil || len(upd.Successes) != 2 {
		t.Fatalf("bulk update = %+v, %v", upd, err)
	}
	purged, err := e.store.PartialBulkPurge(e.admin, []retentionID{made[0].ID, made[1].ID})
	if err != nil || len(purged.Successes) != 2 || len(purged.Failed) != 0 {
		t.Fatalf("bulk purge = %+v, %v", purged, err)
	}
}

func TestSearchOrdersAreServedByAnIndex(t *testing.T) {
	e := newEnv(t)
	spec, orders := retentionpolicystore.SpecOf(e.store)
	searchtest.CheckOrderIndexes(t, e.pool, spec, orders)
}
