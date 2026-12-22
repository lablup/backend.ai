package sessionmetricservice_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/prometheus/promql/parser"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metric"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionmetric"
	sessionmetricservice "github.com/lablup/backend.ai/internal/service/sessionmetric"
)

type fakeStore struct{ grant sessionmetric.Grant }

func (s *fakeStore) Authorize(context.Context, sessionmetric.Request) (sessionmetric.Grant, error) {
	return s.grant, nil
}

func (s *fakeStore) Source(context.Context, datasourceentity.DataSourceID) (datasource.Connection, error) {
	return datasource.Connection{}, nil
}

type fakeMetrics struct {
	queries []metric.Query
	// block holds a query until the context ends or release is closed.
	block, release chan struct{}
}

func (m *fakeMetrics) Query(ctx context.Context, _ datasource.Connection, q metric.Query) (metric.Result, error) {
	m.queries = append(m.queries, q)
	if m.block != nil {
		m.block <- struct{}{}
		select {
		case <-ctx.Done():
			return metric.Result{}, metric.Failed(ctx.Err())
		case <-m.release:
		}
	}
	return metric.Result{Status: "success"}, nil
}

func userContext() context.Context {
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse("0192a000-0000-7000-8000-000000000001")), Role: rbac.User}
	return requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
}

func newService(t *testing.T, grant sessionmetric.Grant, m *fakeMetrics, o sessionmetricservice.Options) *sessionmetricservice.Service {
	t.Helper()
	s, err := sessionmetricservice.New(sessionmetricservice.Deps{Store: &fakeStore{grant: grant}, Metrics: m}, o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

const projectID = "0192a000-0000-7000-8000-0000000000aa"

func sessionA() entity.SessionID {
	return entity.NewID[entity.SessionKind](uuid.MustParse("0192a000-0000-7000-8000-0000000000b1"))
}

func sessionB() entity.SessionID {
	return entity.NewID[entity.SessionKind](uuid.MustParse("0192a000-0000-7000-8000-0000000000b2"))
}

func projectScope() sessionmetric.Scope {
	return sessionmetric.Scope{Kind: sessionmetric.ScopeProject, ID: uuid.MustParse(projectID)}
}

// selectors returns the matchers of every series selector of the query.
func selectors(t *testing.T, expr string) []string {
	t.Helper()
	tree, err := parser.NewParser(parser.Options{}).ParseExpr(expr)
	if err != nil {
		t.Fatalf("%s: %v", expr, err)
	}
	var out []string
	parser.Inspect(tree, func(n parser.Node, _ []parser.Node) error {
		if s, ok := n.(*parser.VectorSelector); ok {
			out = append(out, s.String())
		}
		return nil
	})
	return out
}

func TestEverySelectorGetsTheCondition(t *testing.T) {
	want := `backendai_project_id="` + projectID + `"`
	queries := map[string]int{
		`up`:                                       1,
		`a + on(x) group_left b`:                   2,
		`sum by (x) (rate(a[5m] offset 1h))`:       1,
		`max_over_time(rate(a[5m])[1h:1m])`:        1,
		`a @ 1000 or -b unless (c and d)`:          4,
		`topk(scalar(count(a)), b)`:                2,
		`quantile_over_time(scalar(a), b[5m])`:     2,
		`label_replace(a, "x", "$1", "y", "(.*)")`: 1,
		`{__name__=~".+"}`:                         1,
		`absent(a{job="x"})`:                       1,
		`a{backendai_project_id="` + projectID + `", backendai_session_id="s", backendai_kernel_id!="k"}`: 1,
	}
	for expr, n := range queries {
		m := &fakeMetrics{}
		s := newService(t, sessionmetric.Grant{}, m, sessionmetricservice.Options{})
		if _, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: expr}); err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		got := selectors(t, m.queries[0].Expr)
		if len(got) != n {
			t.Fatalf("%s: %d selectors in %s", expr, len(got), m.queries[0].Expr)
		}
		for _, sel := range got {
			if strings.Count(sel, want) != 1 {
				t.Errorf("%s: selector %s", expr, sel)
			}
		}
	}
}

func TestPartialGrantReadsTheSessionIDs(t *testing.T) {
	grant := sessionmetric.Grant{Partial: true, Sessions: []entity.SessionID{sessionA(), sessionB()}}
	ids := `backendai_session_id=~"` + sessionA().UUID().String() + "|" + sessionB().UUID().String() + `"`
	m := &fakeMetrics{}
	s := newService(t, grant, m, sessionmetricservice.Options{})
	narrowed := `up{backendai_session_id="` + sessionA().UUID().String() + `"}`
	for _, expr := range []string{`up`, narrowed} {
		if _, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: expr}); err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
	}
	for _, q := range m.queries {
		if !strings.Contains(q.Expr, ids) || !strings.Contains(q.Expr, projectID) || len(q.Conditions) != 2 {
			t.Errorf("query = %+v", q)
		}
	}
	_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up{backendai_session_id="other"}`})
	wantKind(t, err, errcode.InvalidInput)

	over := newService(t, grant, m, sessionmetricservice.Options{MaxSessions: 1})
	_, err = over.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
	wantKind(t, err, errcode.InvalidInput)
	if len(m.queries) != 2 {
		t.Fatalf("%d queries reached the store, want 2", len(m.queries))
	}
}

func TestNodeScopesLeaveOutNodeSeries(t *testing.T) {
	want := `backendai_session_id!=""`
	for _, kind := range []sessionmetric.ScopeKind{sessionmetric.ScopeAgent, sessionmetric.ScopeResourceGroup, sessionmetric.ScopeGlobal} {
		m := &fakeMetrics{}
		s := newService(t, sessionmetric.Grant{}, m, sessionmetricservice.Options{})
		var err error
		if kind == sessionmetric.ScopeGlobal {
			_, err = s.AdminQuery(userContext(), sessionmetric.Input{Query: `up`})
		} else {
			_, err = s.ScopedQuery(userContext(), sessionmetric.Scope{Kind: kind, ID: uuid.MustParse(projectID)}, sessionmetric.Input{Query: `up`})
		}
		if err != nil || !strings.Contains(m.queries[0].Expr, want) {
			t.Fatalf("%s: %v %+v", kind, err, m.queries)
		}
	}
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{}, m, sessionmetricservice.Options{})
	if _, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`}); err != nil || strings.Contains(m.queries[0].Expr, want) {
		t.Fatalf("project scope: %v %+v", err, m.queries)
	}
}

func wantKind(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	if got, ok := errcode.KindOf(err); !ok || got != kind {
		t.Fatalf("err = %v, want %s", err, kind)
	}
}

func TestRefusedQueries(t *testing.T) {
	now := time.Now()
	rng := func(span time.Duration, step string) *metric.TimeRange {
		return &metric.TimeRange{Start: now.Add(-span), End: now, Step: step}
	}
	tests := []sessionmetric.Input{
		{Query: `up{backendai_project_id="0192a000-0000-7000-8000-0000000000ff"}`},
		{Query: `up{backendai_project_id!="x"}`},
		{Query: `up{backendai_project_id=~".+"}`},
		{Query: `up{backendai_project_id!~"x"}`},
		{Query: `sum(rate(up{"backendai_project_id"=""}[5m]))`},
		{Query: `label_replace(up, "backendai_session_id", "x", "a", "(.*)")`},
		{Query: `label_replace(up, ("backendai_session_id"), "x", "a", "(.*)")`},
		{Query: `label_join(up, "backendai_user_id", ",", "a")`},
		{Query: `count_values("backendai_project_id", up)`},
		{Query: `absent(up{backendai_session_id="x"})`},
		{Query: `absent_over_time((up{backendai_kernel_id="x"})[5m])`},
		{Query: `info(up)`},
		{Query: `sort_by_label(up, "a")`},
		{Query: `limitk(1, up)`},
		{Query: `up[5m] smoothed`},
		{Query: `up{`},
		{Query: ``},
		{Query: strings.Repeat("u", sessionmetricservice.DefaultMaxQueryBytes+1)},
		{Query: `rate(up[32d])`},
		{Query: `max_over_time(rate(up[20d])[20d:1h])`},
		{Query: `max_over_time(up[1d:1s])`},
		{Query: `max_over_time(max_over_time(up[1h:1s])[1h:1s])`},
		{Query: `up`, Range: rng(91*24*time.Hour, "1d")},
		{Query: `up`, Range: rng(24*time.Hour, "1s")},
		{Query: `up`, Range: rng(time.Hour, "0s")},
		{Query: `up`, Range: rng(-time.Hour, "1m")},
		{Query: `up`, Range: rng(time.Hour, "1m"), Time: &now},
	}
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{}, m, sessionmetricservice.Options{})
	for _, in := range tests {
		_, err := s.ScopedQuery(userContext(), projectScope(), in)
		if got, ok := errcode.KindOf(err); !ok || got != errcode.InvalidInput {
			t.Errorf("%.80s (%+v): err = %v", in.Query, in.Range, err)
		}
	}
	if len(m.queries) != 0 {
		t.Fatalf("%d refused queries reached the store", len(m.queries))
	}
}

func TestTimeLimitAndConcurrency(t *testing.T) {
	slow := &fakeMetrics{block: make(chan struct{}, 1), release: make(chan struct{})}
	s := newService(t, sessionmetric.Grant{}, slow, sessionmetricservice.Options{Timeout: time.Millisecond})
	_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
	wantKind(t, err, errcode.InvalidInput)

	held := &fakeMetrics{block: make(chan struct{}), release: make(chan struct{})}
	s = newService(t, sessionmetric.Grant{}, held, sessionmetricservice.Options{MaxConcurrent: 1})
	first := make(chan error)
	go func() {
		_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
		first <- err
	}()
	<-held.block
	_, err = s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
	wantKind(t, err, errcode.TooManyRequests)
	close(held.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}
