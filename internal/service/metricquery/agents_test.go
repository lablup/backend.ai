package metricqueryservice_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	metricqueryservice "github.com/lablup/backend.ai/internal/service/metricquery"
)

type fakeAgentStore struct{ err error }

func (s fakeAgentStore) AuthorizeAgents(context.Context, agentmetric.Request) (datasource.Decided[agentmetric.Grant], error) {
	return datasource.Decided[agentmetric.Grant]{}, s.err
}

func newAgents(t *testing.T, e *metricqueryservice.Engine, s fakeAgentStore) *metricqueryservice.Agents {
	t.Helper()
	a, err := metricqueryservice.NewAgents(e, s)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const nodeID = "0192a000-0000-7000-8000-0000000000cc"

func TestNodeQueriesLeaveOutSessionAndProjectSeries(t *testing.T) {
	none := []string{`backendai_session_id=""`, `backendai_project_id=""`}
	tests := []struct {
		scope agentmetric.Scope
		want  []string
	}{
		{agentmetric.Scope{Kind: agentmetric.ScopeAgent, ID: uuid.MustParse(nodeID)}, []string{`backendai_agent_id="` + nodeID + `"`}},
		{agentmetric.Scope{Kind: agentmetric.ScopeResourceGroup, ID: uuid.MustParse(nodeID)}, []string{`backendai_resource_group_id="` + nodeID + `"`, `backendai_agent_id!=""`}},
		{agentmetric.Scope{Kind: agentmetric.ScopeGlobal}, []string{`backendai_agent_id!=""`}},
	}
	for _, tt := range tests {
		m := &fakeMetrics{}
		a := newAgents(t, newEngine(t, m, metricqueryservice.Options{}), fakeAgentStore{})
		query := func(expr string) error {
			if tt.scope.Kind == agentmetric.ScopeGlobal {
				_, err := a.AdminQuery(userContext(), metric.Input{Query: expr})
				return err
			}
			_, err := a.ScopedQuery(userContext(), tt.scope, metric.Input{Query: expr})
			return err
		}
		if err := query(`a + rate(b[5m])`); err != nil {
			t.Fatalf("%s: %v", tt.scope.Kind, err)
		}
		got := selectors(t, m.queries[0].Expr)
		if len(got) != 2 {
			t.Fatalf("%s: selectors = %v", tt.scope.Kind, got)
		}
		for _, sel := range got {
			for _, want := range append(tt.want, none...) {
				if !strings.Contains(sel, want) {
					t.Errorf("%s: selector %s has no %s", tt.scope.Kind, sel, want)
				}
			}
		}
		for _, expr := range []string{`up{backendai_session_id="x"}`, `up{backendai_session_id!=""}`, `up{backendai_project_id=~".+"}`, `label_replace(up, "backendai_agent_id", "x", "a", "(.*)")`} {
			wantKind(t, query(expr), errcode.InvalidInput)
		}
		if len(m.queries) != 1 {
			t.Fatalf("%s: a refused query reached the store", tt.scope.Kind)
		}
	}
}

func TestARefusedAgentScopeQueriesNothing(t *testing.T) {
	m := &fakeMetrics{}
	a := newAgents(t, newEngine(t, m, metricqueryservice.Options{}), fakeAgentStore{err: agentmetric.Forbidden()})
	scope := agentmetric.Scope{Kind: agentmetric.ScopeAgent, ID: uuid.MustParse(nodeID)}
	_, err := a.ScopedQuery(userContext(), scope, metric.Input{Query: `up`})
	wantKind(t, err, errcode.Forbidden)
	_, err = a.ScopedNames(userContext(), scope, metric.ValuesInput{})
	wantKind(t, err, errcode.Forbidden)
	if len(m.queries)+len(m.values) != 0 {
		t.Fatal("the store was queried")
	}
}

func TestListsSendTheConditionsOfAQuery(t *testing.T) {
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{Partial: true, PartialDeployments: true}, m, metricqueryservice.Options{MaxValues: 7})
	at := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	in := metric.ValuesInput{End: &at}
	if _, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScopedNames(userContext(), projectScope(), in); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ScopedLabelValues(userContext(), projectScope(), "value_type", in); err != nil {
		t.Fatal(err)
	}
	for i, label := range []string{metric.NameLabel, "value_type"} {
		got := m.values[i]
		if got.Label != label || got.Limit != 7 || !got.End.Equal(at) || !got.Start.Equal(at.Add(-time.Hour)) {
			t.Errorf("list = %+v", got)
		}
		if len(got.Conditions) != 2 || got.Conditions[0] != m.queries[0].Conditions[0] || got.Conditions[1] != m.queries[0].Conditions[1] {
			t.Errorf("conditions = %+v, want those of the query %+v", got.Conditions, m.queries[0].Conditions)
		}
	}
}

func TestListsRefuseOtherLabelsAndLongRanges(t *testing.T) {
	m := &fakeMetrics{}
	e := newEngine(t, m, metricqueryservice.Options{})
	a := newAgents(t, e, fakeAgentStore{})
	s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{})
	for _, label := range []string{"backendai_user_id", "backendai_session_id", "__name__", "instance", ""} {
		_, err := s.ScopedLabelValues(userContext(), projectScope(), label, metric.ValuesInput{})
		wantKind(t, err, errcode.InvalidInput)
		_, err = a.AdminLabelValues(userContext(), label, metric.ValuesInput{})
		wantKind(t, err, errcode.InvalidInput)
	}
	end := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	long, after := end.Add(-91*24*time.Hour), end.Add(time.Second)
	for _, start := range []time.Time{long, after} {
		_, err := a.AdminNames(userContext(), metric.ValuesInput{Start: &start, End: &end})
		wantKind(t, err, errcode.InvalidInput)
	}
	if len(m.values) != 0 {
		t.Fatalf("%d refused lists reached the store", len(m.values))
	}
}

// The queries of a user count together over sessions and agents.
func TestSessionsAndAgentsShareTheConcurrency(t *testing.T) {
	held := &fakeMetrics{block: make(chan struct{}), release: make(chan struct{})}
	e := newEngine(t, held, metricqueryservice.Options{MaxConcurrent: 1})
	s, err := metricqueryservice.NewSessions(e, &fakeStore{})
	if err != nil {
		t.Fatal(err)
	}
	first := make(chan error)
	go func() {
		_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
		first <- err
	}()
	<-held.block
	_, err = newAgents(t, e, fakeAgentStore{}).AdminQuery(userContext(), metric.Input{Query: `up`})
	wantKind(t, err, errcode.TooManyRequests)
	close(held.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}
