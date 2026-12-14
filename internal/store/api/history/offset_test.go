package historystore_test

import (
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func recordIDs(res query.Result[history.Record]) []uuid.UUID {
	out := make([]uuid.UUID, len(res.Items))
	for i, r := range res.Items {
		out[i] = r.ID.UUID()
	}
	return out
}

func TestGlobalOffsetSearch(t *testing.T) {
	e := newEnv(t)
	a, b := domainTarget(), domainTarget()
	oldest := e.insert(t, row{target: a, at: ago(3 * time.Hour)})
	middle := e.insert(t, row{target: b, at: ago(2 * time.Hour), category: "desired_state", to: "purged"})
	newest := e.insert(t, row{target: a, at: ago(time.Hour)})
	all := []uuid.UUID{newest, middle, oldest}

	t.Run("every record newest first with the total", func(t *testing.T) {
		res, err := e.store.GlobalSearch(e.admin, history.SearchInput{})
		if err != nil || !slices.Equal(recordIDs(res), all) || res.Total != 3 || res.HasNext || res.HasPrevious {
			t.Fatalf("result = %v total %d, %v; want %v", recordIDs(res), res.Total, err, all)
		}
		if r := res.Items[0]; r.TargetType != typeDomain || r.TargetID != a.ID || r.ToState != "deleted" {
			t.Errorf("record = %+v", r)
		}
	})
	t.Run("a record created a moment ago is read: the settle window is the cursor's", func(t *testing.T) {
		fresh := e.insert(t, row{target: a, at: ago(time.Second)})
		res, err := e.store.GlobalSearch(e.admin, history.SearchInput{})
		if err != nil || res.Total != 4 || recordIDs(res)[0] != fresh {
			t.Fatalf("result = %v total %d, %v; want the fresh record first", recordIDs(res), res.Total, err)
		}
		e.exec(t, `DELETE FROM transition_history WHERE id = $1`, fresh)
	})
	t.Run("paging keeps the total", func(t *testing.T) {
		res, err := e.store.GlobalSearch(e.admin, history.SearchInput{Page: query.Page{Limit: new(1), Offset: new(1)}})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{middle}) || res.Total != 3 || !res.HasNext || !res.HasPrevious {
			t.Fatalf("result = %v %+v, %v", recordIDs(res), res, err)
		}
	})
	t.Run("the filter applies to the page and the total", func(t *testing.T) {
		f := history.Filter{Category: &query.EnumFilter[history.Category]{Equals: new(history.CategoryDesiredState)}}
		res, err := e.store.GlobalSearch(e.admin, history.SearchInput{Filter: f})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{middle}) || res.Total != 1 {
			t.Fatalf("result = %v total %d, %v", recordIDs(res), res.Total, err)
		}
	})
	t.Run("the selection leaves out the count or the records", func(t *testing.T) {
		res, err := e.store.GlobalSearch(e.admin, history.SearchInput{Skip: query.Skip{Items: true}})
		if err != nil || len(res.Items) != 0 || res.Total != 3 {
			t.Errorf("count only = %+v, %v", res, err)
		}
		res, err = e.store.GlobalSearch(e.admin, history.SearchInput{Skip: query.Skip{Total: true}})
		if err != nil || len(res.Items) != 3 || res.Total != 0 {
			t.Errorf("rows only = %+v, %v", res, err)
		}
	})
	t.Run("a bad page is a bad request", func(t *testing.T) {
		_, err := e.store.GlobalSearch(e.admin, history.SearchInput{Page: query.Page{Limit: new(1000)}})
		wantCode(t, err, "transition-history_search_bad-request")
	})
	t.Run("the gate is that of the cursor search", func(t *testing.T) {
		if res, err := e.store.GlobalSearch(e.monitor, history.SearchInput{}); err != nil || res.Total != 3 {
			t.Errorf("monitor = %+v, %v", res, err)
		}
		_, err := e.store.GlobalSearch(e.user, history.SearchInput{})
		wantCode(t, err, "transition-history_search_forbidden")
		_, err = e.store.GlobalSearch(t.Context(), history.SearchInput{})
		wantCode(t, err, "transition-history_search_unauthorized")
	})
}

func TestScopedOffsetSearch(t *testing.T) {
	e := newEnv(t)
	owner := userCtx(rbac.User)
	mine, _ := e.target(t, userOf(owner))
	other := domainTarget()
	first := e.insert(t, row{target: mine, at: ago(2 * time.Hour)})
	second := e.insert(t, row{target: mine, at: ago(time.Hour), category: "desired_state", to: "purged"})
	otherRecord := e.insert(t, row{target: other, at: ago(30 * time.Minute)})

	t.Run("the owner reads its target with the total", func(t *testing.T) {
		res, err := e.store.ScopedSearch(owner, []history.Target{mine}, history.SearchInput{})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{second, first}) || res.Total != 2 {
			t.Fatalf("result = %v total %d, %v", recordIDs(res), res.Total, err)
		}
	})
	t.Run("paging and the filter apply inside the target", func(t *testing.T) {
		res, err := e.store.ScopedSearch(owner, []history.Target{mine}, history.SearchInput{Page: query.Page{Limit: new(1), Offset: new(1)}})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{first}) || res.Total != 2 || !res.HasPrevious {
			t.Fatalf("page = %v %+v, %v", recordIDs(res), res, err)
		}
		f := history.Filter{Category: &query.EnumFilter[history.Category]{Equals: new(history.CategoryDesiredState)}}
		res, err = e.store.ScopedSearch(owner, []history.Target{mine}, history.SearchInput{Filter: f})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{second}) || res.Total != 1 {
			t.Fatalf("filtered = %v total %d, %v", recordIDs(res), res.Total, err)
		}
	})
	t.Run("a superadmin and a monitor read any target", func(t *testing.T) {
		res, err := e.store.ScopedSearch(e.admin, []history.Target{other}, history.SearchInput{})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{otherRecord}) {
			t.Errorf("admin = %v, %v", recordIDs(res), err)
		}
		res, err = e.store.ScopedSearch(e.monitor, []history.Target{other}, history.SearchInput{})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{otherRecord}) {
			t.Errorf("monitor = %v, %v", recordIDs(res), err)
		}
	})
	t.Run("a target the caller cannot read is a bad request, like a missing one", func(t *testing.T) {
		_, err := e.store.ScopedSearch(owner, []history.Target{other}, history.SearchInput{})
		wantCode(t, err, "domain_search_bad-request")
		_, err = e.store.ScopedSearch(owner, []history.Target{domainTarget()}, history.SearchInput{})
		wantCode(t, err, "domain_search_bad-request")
	})
	t.Run("several targets read the records of each", func(t *testing.T) {
		res, err := e.store.ScopedSearch(e.admin, []history.Target{mine, other}, history.SearchInput{})
		if err != nil || !slices.Equal(recordIDs(res), []uuid.UUID{otherRecord, second, first}) || res.Total != 3 {
			t.Fatalf("result = %v total %d, %v", recordIDs(res), res.Total, err)
		}
	})
	t.Run("every target must be readable", func(t *testing.T) {
		_, err := e.store.ScopedSearch(owner, []history.Target{other, mine}, history.SearchInput{})
		wantCode(t, err, "domain_search_bad-request")
	})
	t.Run("no target or an empty target is a bad request", func(t *testing.T) {
		_, err := e.store.ScopedSearch(e.admin, nil, history.SearchInput{})
		wantCode(t, err, "transition-history-target_search_bad-request")
		_, err = e.store.ScopedSearch(e.admin, []history.Target{}, history.SearchInput{})
		wantCode(t, err, "transition-history-target_search_bad-request")
		_, err = e.store.ScopedSearch(e.admin, []history.Target{mine, {}}, history.SearchInput{})
		wantCode(t, err, "transition-history-target_search_bad-request")
	})
	t.Run("the selection", func(t *testing.T) {
		res, err := e.store.ScopedSearch(owner, []history.Target{mine}, history.SearchInput{Skip: query.Skip{Items: true}})
		if err != nil || len(res.Items) != 0 || res.Total != 2 {
			t.Errorf("count only = %+v, %v", res, err)
		}
	})
}
