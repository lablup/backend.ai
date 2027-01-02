package metricqueryservice_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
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
	metricqueryservice "github.com/lablup/backend.ai/internal/service/metricquery"
)

type fakeStore struct {
	grant    sessionmetric.Grant
	source   datasource.Source
	requests []sessionmetric.Request
}

func (s *fakeStore) AuthorizeSessions(_ context.Context, req sessionmetric.Request) (datasource.Decided[sessionmetric.Grant], error) {
	s.requests = append(s.requests, req)
	return datasource.Decided[sessionmetric.Grant]{Grant: s.grant, Source: s.source}, nil
}

type fakeMetrics struct {
	queries []metric.Query
	values  []metric.ValuesQuery
	// conns are the connections of the queries and lists.
	conns []datasource.Connection
	// answer is what a query returns; nil means a success with no series.
	answer *metric.Result
	// block holds a query until the context ends or release is closed.
	block, release chan struct{}
}

func (m *fakeMetrics) Query(ctx context.Context, conn datasource.Connection, q metric.Query) (metric.Result, error) {
	m.conns = append(m.conns, conn)
	m.queries = append(m.queries, q)
	if m.block != nil {
		m.block <- struct{}{}
		select {
		case <-ctx.Done():
			return metric.Result{}, metric.Failed(ctx.Err())
		case <-m.release:
		}
	}
	if m.answer != nil {
		return *m.answer, nil
	}
	return metric.Result{Status: "success"}, nil
}

func userContext() context.Context {
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse("0192a000-0000-7000-8000-000000000001")), Role: rbac.User}
	return requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
}

func newService(t *testing.T, grant sessionmetric.Grant, m *fakeMetrics, o metricqueryservice.Options) *metricqueryservice.Sessions {
	t.Helper()
	return newSessions(t, &fakeStore{grant: grant}, m, o)
}

func newSessions(t *testing.T, store *fakeStore, m *fakeMetrics, o metricqueryservice.Options) *metricqueryservice.Sessions {
	t.Helper()
	s, err := metricqueryservice.NewSessions(newEngine(t, m, o), store)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newEngine(t *testing.T, m *fakeMetrics, o metricqueryservice.Options) *metricqueryservice.Engine {
	t.Helper()
	e, err := metricqueryservice.NewEngine(metricqueryservice.EngineDeps{Metrics: m}, o)
	if err != nil {
		t.Fatal(err)
	}
	return e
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

func (m *fakeMetrics) LabelValues(_ context.Context, conn datasource.Connection, q metric.ValuesQuery) ([]string, error) {
	m.conns = append(m.conns, conn)
	m.values = append(m.values, q)
	return []string{"a"}, nil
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
		s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{})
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
	grant := sessionmetric.Grant{Partial: true, Sessions: []entity.SessionID{sessionA(), sessionB()}, PartialDeployments: true}
	ids := `backendai_session_id=~"` + sessionA().UUID().String() + "|" + sessionB().UUID().String() + `"`
	m := &fakeMetrics{}
	s := newService(t, grant, m, metricqueryservice.Options{})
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
	// A condition of the query on the session label stays beside the list.
	for _, own := range []string{`backendai_session_id="other"`, `backendai_session_id!="x"`, `backendai_session_id=~"a.*"`} {
		m.queries = m.queries[:2]
		if _, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: "up{" + own + "}"}); err != nil {
			t.Fatalf("%s: %v", own, err)
		}
		if got := m.queries[2].Expr; !strings.Contains(got, own) || !strings.Contains(got, ids) {
			t.Errorf("%s: query = %s", own, got)
		}
	}
	_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `absent(up{backendai_session_id="` + sessionA().UUID().String() + `"})`})
	wantKind(t, err, errcode.InvalidInput)
	m.queries = m.queries[:2]

	over := newService(t, grant, m, metricqueryservice.Options{MaxSessions: 1})
	_, err = over.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
	wantKind(t, err, errcode.InvalidInput)
	if len(m.queries) != 2 {
		t.Fatalf("%d queries reached the store, want 2", len(m.queries))
	}
}

// The limit of a partial grant counts the ids that become a condition: those of the sessions and of
// the deployments the user reads one by one, and none when every deployment is read.
func TestTheLimitCountsTheIDsOfTheCondition(t *testing.T) {
	deployments := []entity.DeploymentID{entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))}
	options := metricqueryservice.Options{MaxSessions: 2}
	both := sessionmetric.Grant{
		Partial: true, Sessions: []entity.SessionID{sessionA(), sessionB()},
		PartialDeployments: true, Deployments: deployments,
	}
	_, err := newService(t, both, &fakeMetrics{}, options).ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
	wantKind(t, err, errcode.InvalidInput)
	every := sessionmetric.Grant{Partial: true, Sessions: []entity.SessionID{sessionA(), sessionB()}}
	if _, err := newService(t, every, &fakeMetrics{}, options).ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`}); err != nil {
		t.Fatal(err)
	}
}

// A user that reads no session and every deployment adds no condition on the session label, so a
// query with its own matcher on it is not refused.
func TestNoReadableSessionTakesASessionMatcher(t *testing.T) {
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{Partial: true}, m, metricqueryservice.Options{})
	if _, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up{backendai_session_id!=""}`}); err != nil {
		t.Fatal(err)
	}
}

func TestNodeScopesLeaveOutNodeSeries(t *testing.T) {
	want := `backendai_project_id!=""`
	for _, kind := range []sessionmetric.ScopeKind{sessionmetric.ScopeAgent, sessionmetric.ScopeResourceGroup, sessionmetric.ScopeGlobal} {
		m := &fakeMetrics{}
		s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{})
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
	s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{})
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
		{Query: strings.Repeat("u", metricqueryservice.DefaultMaxQueryBytes+1)},
		{Query: `rate(up[32d])`},
		{Query: `max_over_time(rate(up[20d])[20d:1h])`},
		{Query: `max_over_time(up[1d:1s])`},
		{Query: `max_over_time(max_over_time(up[2h:1s])[2h:1s])`},
		{Query: `max_over_time(up[1h:1s])`, Range: rng(3*time.Hour, "1h")},
		{Query: `max_over_time(up[8d:])`},
		{Query: `up`, Range: rng(91*24*time.Hour, "1d")},
		{Query: `up`, Range: rng(24*time.Hour, "1s")},
		{Query: `up`, Range: rng(time.Hour, "0s")},
		{Query: `up`, Range: rng(-time.Hour, "1m")},
		{Query: `up`, Range: rng(time.Hour, "1m"), Time: &now},
	}
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{})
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
	s := newService(t, sessionmetric.Grant{}, slow, metricqueryservice.Options{Timeout: time.Millisecond})
	_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`})
	wantKind(t, err, errcode.InvalidInput)

	held := &fakeMetrics{block: make(chan struct{}), release: make(chan struct{})}
	s = newService(t, sessionmetric.Grant{}, held, metricqueryservice.Options{MaxConcurrent: 1})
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

// A node scope keeps the condition of the query on the session label beside its own; a session
// scope takes no other session.
func TestSessionLabelBesideTheCondition(t *testing.T) {
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{})
	in := sessionmetric.Input{Query: `up{backendai_session_id="x"}`}
	if _, err := s.AdminQuery(userContext(), in); err != nil {
		t.Fatal(err)
	}
	if got := m.queries[0].Expr; got != `up{backendai_project_id!="",backendai_session_id="x"}` && got != `up{backendai_session_id="x",backendai_project_id!=""}` {
		t.Fatalf("query = %s", got)
	}
	_, err := s.ScopedQuery(userContext(), sessionmetric.Scope{Kind: sessionmetric.ScopeSession, ID: uuid.MustParse(projectID)}, in)
	wantKind(t, err, errcode.InvalidInput)
}

func TestTheRewrittenQueryHasALimit(t *testing.T) {
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{MaxRewrittenBytes: 100})
	if _, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: `up`}); err != nil {
		t.Fatal(err)
	}
	for _, expr := range []string{`a + b`, `up{job="` + strings.Repeat("x", 90) + `"}`} {
		_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: expr})
		wantKind(t, err, errcode.InvalidInput)
	}
	if len(m.queries) != 1 {
		t.Fatalf("%d queries reached the store", len(m.queries))
	}
}

// The store is asked for the sessions of the times the query reads.
func TestTheTimeTheQueryReads(t *testing.T) {
	at := time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC)
	start := at.Add(-time.Hour)
	const day = 24 * time.Hour
	tests := []struct {
		expr     string
		ranged   bool
		from, to time.Time
	}{
		{`up`, false, at.Add(-5 * time.Minute), at},
		{`rate(up[1h] offset 1d)`, false, at.Add(-day - time.Hour), at.Add(-day)},
		{`up offset -1h`, false, at.Add(time.Hour - 5*time.Minute), at.Add(time.Hour)},
		{`up @ 1000`, false, time.Unix(1000, 0).Add(-5 * time.Minute), time.Unix(1000, 0)},
		{`max_over_time(rate(up[10m])[1h:] offset 1h)`, false, at.Add(-2*time.Hour - 10*time.Minute), at.Add(-time.Hour)},
		{`up + a offset 2d`, false, at.Add(-2*day - 5*time.Minute), at},
		{`up`, true, start.Add(-5 * time.Minute), at},
		{`up @ start()`, true, start.Add(-5 * time.Minute), start},
		{`vector(1)`, true, start, at},
	}
	for _, tt := range tests {
		store := &fakeStore{}
		s := newSessions(t, store, &fakeMetrics{}, metricqueryservice.Options{})
		in := sessionmetric.Input{Query: tt.expr, Time: &at}
		if tt.ranged {
			in = sessionmetric.Input{Query: tt.expr, Range: &metric.TimeRange{Start: start, End: at, Step: "1m"}}
		}
		if _, err := s.ScopedQuery(userContext(), projectScope(), in); err != nil {
			t.Fatalf("%s: %v", tt.expr, err)
		}
		if got := store.requests[0]; !got.From.Equal(tt.from) || !got.To.Equal(tt.to) {
			t.Errorf("%s: read %s to %s, want %s to %s", tt.expr, got.From, got.To, tt.from, tt.to)
		}
	}
}

// A user that reads no session of a scope queries the store with a condition no series meets on
// every selector, and gets the answer of the store as it is.
func TestNoReadableSessionQueriesTheStore(t *testing.T) {
	answer := metric.Result{Status: "success", ResultType: "vector", Result: []metric.Series{{Values: []metric.Point{{Timestamp: 1, Value: "0"}}}}}
	m := &fakeMetrics{answer: &answer}
	s := newService(t, sessionmetric.Grant{Partial: true, PartialDeployments: true}, m, metricqueryservice.Options{})
	matchers := `backendai_project_id="` + projectID + `",backendai_session_id=~"` + uuid.Nil.String() + `"`
	tests := []struct{ expr, want string }{
		{`sum(up) or vector(0)`, `sum(up{` + matchers + `}) or vector(0)`},
		{`absent(up)`, `absent(up{` + matchers + `})`},
	}
	for i, tt := range tests {
		got, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: tt.expr})
		if err != nil || !reflect.DeepEqual(got, answer) {
			t.Fatalf("%s = %+v, %v, want the answer of the store", tt.expr, got, err)
		}
		if len(m.queries) != i+1 || m.queries[i].Expr != tt.want {
			t.Fatalf("%s: queries = %+v, want %s", tt.expr, m.queries, tt.want)
		}
	}
}

func TestTimesTheDatabaseCannotTakeAreRefused(t *testing.T) {
	m := &fakeMetrics{}
	s := newService(t, sessionmetric.Grant{}, m, metricqueryservice.Options{})
	far := time.Date(9999, 12, 31, 23, 0, 0, 0, time.UTC)
	for _, in := range []sessionmetric.Input{
		{Query: `up @ 1000000000000000`},
		{Query: `up @ -1000000000000000`},
		{Query: `up offset 100y`, Time: new(time.Date(10, 1, 1, 0, 0, 0, 0, time.UTC))},
		{Query: `up offset -100y`, Time: &far},
	} {
		_, err := s.ScopedQuery(userContext(), projectScope(), in)
		if got, ok := errcode.KindOf(err); !ok || got != errcode.InvalidInput {
			t.Errorf("%s: err = %v", in.Query, err)
		}
	}
	if len(m.queries) != 0 {
		t.Fatalf("%d queries reached the store", len(m.queries))
	}
}

// A data source that cannot be used is answered after the refusals of the request.
func TestAnUnusableDataSourceIsAnsweredLast(t *testing.T) {
	m := &fakeMetrics{}
	store := &fakeStore{source: datasource.Source{Err: metric.NoStore(&datasource.SecretError{Name: "default", Err: errors.New("no key")})}}
	s := newSessions(t, store, m, metricqueryservice.Options{MaxSessions: 1, MaxRewrittenBytes: 100, MaxQueryBytes: 200})
	query := func(expr string) error {
		_, err := s.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: expr})
		return err
	}
	names := func() error {
		_, err := s.ScopedNames(userContext(), projectScope(), metric.ValuesInput{})
		return err
	}
	wantKind(t, query(`up`), errcode.Unavailable)
	wantKind(t, names(), errcode.Unavailable)
	wantKind(t, query(`up{job="`+strings.Repeat("x", 200)+`"}`), errcode.InvalidInput)
	wantKind(t, query(`up{job="`+strings.Repeat("x", 90)+`"}`), errcode.InvalidInput)
	store.grant = sessionmetric.Grant{Partial: true, Sessions: []entity.SessionID{sessionA(), sessionB()}}
	wantKind(t, query(`up`), errcode.InvalidInput)
	wantKind(t, names(), errcode.InvalidInput)
	if len(m.queries)+len(m.values) != 0 {
		t.Fatal("the metric store was queried")
	}
}

// The connection the store read, secret included, is the one the metric store gets.
func TestTheConnectionReachesTheMetricStore(t *testing.T) {
	conn := datasource.Connection{
		ID:     entity.NewID[datasourceentity.Kind](uuid.MustParse("0192a000-0000-7000-8000-0000000000c1")),
		Secret: json.RawMessage(`{"token":"t"}`),
	}
	m := &fakeMetrics{}
	svc := newSessions(t, &fakeStore{source: datasource.Source{Connection: conn}}, m, metricqueryservice.Options{})
	if _, err := svc.ScopedQuery(userContext(), projectScope(), sessionmetric.Input{Query: "up"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ScopedNames(userContext(), projectScope(), metric.ValuesInput{}); err != nil {
		t.Fatal(err)
	}
	if len(m.conns) != 2 {
		t.Fatalf("conns = %d, want 2", len(m.conns))
	}
	for _, got := range m.conns {
		if got.ID != conn.ID || string(got.Secret) != string(conn.Secret) {
			t.Fatalf("got %s with secret of %d bytes", got, len(got.Secret))
		}
	}
}
