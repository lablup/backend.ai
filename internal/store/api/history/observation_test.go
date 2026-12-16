package historystore_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/history"
	"github.com/lablup/backend.ai/internal/domain/query"
)

const typeAgent entity.Type = "agent"

// observe seeds one external object of the agent with the observations the states name, one
// minute apart ending at the time end, and returns their ids oldest first.
func (e *env) observe(t *testing.T, agent uuid.UUID, states []string, end time.Time) []uuid.UUID {
	t.Helper()
	object := uuid.Must(uuid.NewV7())
	if _, err := e.pool.Exec(t.Context(),
		`INSERT INTO runtime_objects (id, external_kind, external_id, target_type, target_id) VALUES ($1, 'agent', $2, 'agent', $3)`,
		object, object.String(), agent); err != nil {
		t.Fatal(err)
	}
	var out []uuid.UUID
	for i, s := range states {
		id := uuid.Must(uuid.NewV7())
		at := end.Add(-time.Duration(len(states)-1-i) * time.Minute)
		if _, err := e.pool.Exec(t.Context(),
			`INSERT INTO runtime_observations (id, created_at, runtime_object_id, target_type, target_id, observed_state, observed_at)
			 VALUES ($1, $2, $3, 'agent', $4, $5, $2)`, id, at, object, agent, s); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

// An agent that lost its heartbeat and reported again shows LOST and ALIVE as observed_state
// records, newest first, among the records of transition_history.
func TestObservationsAreMergedIntoTheSearch(t *testing.T) {
	e := newEnv(t)
	agent := history.Target{Type: typeAgent, ID: uuid.Must(uuid.NewV7())}
	obs := e.observe(t, agent.ID, []string{"alive", "lost", "alive"}, ago(time.Hour))
	state := e.insert(t, row{target: agent, at: ago(90 * time.Minute)})

	check := func(t *testing.T, got []history.Record) {
		t.Helper()
		want := []struct {
			id       uuid.UUID
			cat      history.Category
			from, to string
		}{
			{obs[2], history.CategoryObservedState, "lost", "alive"},
			{obs[1], history.CategoryObservedState, "alive", "lost"},
			{obs[0], history.CategoryObservedState, "", "alive"},
			{state, history.CategoryState, "", "deleted"},
		}
		if len(got) != len(want) {
			t.Fatalf("records = %d, want %d", len(got), len(want))
		}
		for i, w := range want {
			r := got[i]
			from := ""
			if r.FromState != nil {
				from = *r.FromState
			}
			if r.ID.UUID() != w.id || r.Category != w.cat || r.ToState != w.to || (w.cat == history.CategoryObservedState && from != w.from) {
				t.Errorf("record %d = %+v, want %+v", i, r, w)
			}
			if w.cat == history.CategoryObservedState && (r.ActorType != "" || r.ActorID != nil || r.Result != history.ResultSuccess || r.Attempts != 1 || !r.UpdatedAt.Equal(r.CreatedAt)) {
				t.Errorf("observation %d = %+v", i, r)
			}
		}
	}
	t.Run("offset", func(t *testing.T) {
		res, err := e.store.ScopedSearch(e.admin, []history.Target{agent}, history.SearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 4 || res.HasNext {
			t.Errorf("total = %d, has next = %v", res.Total, res.HasNext)
		}
		check(t, res.Items)
	})
	t.Run("cursor", func(t *testing.T) {
		page, err := e.store.ScopedCursorSearch(e.admin, []history.Target{agent}, history.CursorSearchInput{})
		if err != nil {
			t.Fatal(err)
		}
		var got []history.Record
		for _, it := range page.Items {
			got = append(got, it.Record)
		}
		check(t, got)
	})
	t.Run("a page cuts the merge", func(t *testing.T) {
		two := 2
		res, err := e.store.ScopedSearch(e.admin, []history.Target{agent}, history.SearchInput{Page: query.Page{Limit: &two, Offset: &two}})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Items) != 2 || res.Items[0].ID.UUID() != obs[0] || res.Items[1].ID.UUID() != state || res.HasNext {
			t.Errorf("page = %+v", res)
		}
	})
	t.Run("the category picks the table", func(t *testing.T) {
		obsOnly := history.CategoryObservedState
		res, err := e.store.ScopedSearch(e.admin, []history.Target{agent}, history.SearchInput{
			Filter: history.Filter{Category: &query.EnumFilter[history.Category]{Equals: &obsOnly}}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 3 {
			t.Errorf("observed_state total = %d, want 3", res.Total)
		}
		stateOnly := history.CategoryState
		res, err = e.store.ScopedSearch(e.admin, []history.Target{agent}, history.SearchInput{
			Filter: history.Filter{Category: &query.EnumFilter[history.Category]{Equals: &stateOnly}}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 1 || res.Items[0].ID.UUID() != state {
			t.Errorf("state = %+v", res)
		}
	})
	t.Run("an actor condition leaves the observations out", func(t *testing.T) {
		worker := history.ActorWorker
		res, err := e.store.GlobalSearch(e.admin, history.SearchInput{
			Filter: history.Filter{ActorType: &query.EnumFilter[history.ActorType]{NotEquals: &worker}}})
		if err != nil {
			t.Fatal(err)
		}
		if res.Total != 0 {
			t.Errorf("total = %d, want 0", res.Total)
		}
	})
}
