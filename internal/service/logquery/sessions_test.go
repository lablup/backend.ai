package logqueryservice_test

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
	logqueryservice "github.com/lablup/backend.ai/internal/service/logquery"
)

type fakeAuthorizer struct {
	decided datasource.DecidedSources[sessionlog.Grant]
	err     error
	// request is the last one decided.
	request sessionlog.Request
}

// fakeReplicas answers the replicas of the lines and keeps the keys of each read.
type fakeReplicas struct {
	found sessionlog.LineReplicas
	reads []sessionlog.LineKeys
	// requests are the ones each read decided.
	requests []sessionlog.Request
	err      error
}

func (f *fakeReplicas) ReplicasOfLines(_ context.Context, req sessionlog.Request, keys sessionlog.LineKeys) (sessionlog.LineReplicas, error) {
	f.requests, f.reads = append(f.requests, req), append(f.reads, keys)
	return f.found, f.err
}

func (a *fakeAuthorizer) AuthorizeSessionLogs(_ context.Context, req sessionlog.Request) (datasource.DecidedSources[sessionlog.Grant], error) {
	a.request = req
	return a.decided, a.err
}

// fakeLogs is the log stores of several data sources. The Position of a line is its body.
type fakeLogs struct {
	// lines are the lines of each data source, oldest first.
	lines map[datasourceentity.DataSourceID][]logquery.Line
	// most limits the lines of one answer below the limit of the query, zero for none.
	most    int
	failing datasourceentity.DataSourceID
	queries []logquery.Query
	// block holds a query until the context ends or release is closed.
	block, release chan struct{}
}

func (f *fakeLogs) Query(ctx context.Context, conn datasource.Connection, q logquery.Query) (logquery.Result, error) {
	f.queries = append(f.queries, q)
	if f.block != nil {
		f.block <- struct{}{}
		select {
		case <-ctx.Done():
			return logquery.Result{}, logquery.Failed(ctx.Err())
		case <-f.release:
		}
	}
	if conn.ID == f.failing {
		return logquery.Result{}, logquery.Failed(errors.New("down"))
	}
	var matched []logquery.Line
	for _, line := range f.lines[conn.ID] {
		if line.Time != nil && q.Filter.Since != nil && line.Time.Before(*q.Filter.Since) {
			continue
		}
		if line.Time != nil && q.Filter.Until != nil && line.Time.After(*q.Filter.Until) {
			continue
		}
		matched = append(matched, line)
	}
	if q.Order == logquery.NewestFirst {
		slices.Reverse(matched)
	}
	// A line with no time comes before the lines with a time in both orders.
	slices.SortStableFunc(matched, func(a, b logquery.Line) int { return timed(a) - timed(b) })
	if q.After != nil {
		i := slices.IndexFunc(matched, func(l logquery.Line) bool { return l.Body == string(q.After) })
		matched = matched[i+1:]
	}
	most := q.Limit
	if f.most > 0 {
		most = min(most, f.most)
	}
	if len(matched) > most {
		return logquery.Result{Lines: matched[:most], More: true}, nil
	}
	return logquery.Result{Lines: matched}, nil
}

func timed(l logquery.Line) int {
	if l.Time == nil {
		return 0
	}
	return 1
}

type fixedClock struct{ now time.Time }

func (c *fixedClock) Now() time.Time { return c.now }

type fixture struct {
	authorizer *fakeAuthorizer
	logs       *fakeLogs
	replicas   *fakeReplicas
	clock      *fixedClock
	a, b       datasourceentity.DataSourceID
}

func start() time.Time { return time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) }

func line(body string, second int) logquery.Line {
	at := start().Add(time.Duration(second) * time.Second)
	return logquery.Line{Time: &at, Body: body, Position: logquery.Position(body)}
}

// newFixture has two data sources with lines of the same times within and across them.
func newFixture() *fixture {
	a := entity.NewID[datasourceentity.Kind](uuid.MustParse("0192a000-0000-7000-8000-00000000000a"))
	b := entity.NewID[datasourceentity.Kind](uuid.MustParse("0192a000-0000-7000-8000-00000000000b"))
	return &fixture{
		a: a, b: b, replicas: &fakeReplicas{},
		authorizer: &fakeAuthorizer{decided: datasource.DecidedSources[sessionlog.Grant]{
			Sources: []datasource.Source{{Connection: datasource.Connection{ID: a}}, {Connection: datasource.Connection{ID: b}}},
		}},
		logs: &fakeLogs{lines: map[datasourceentity.DataSourceID][]logquery.Line{
			a: {line("a1", 1), line("a2", 2), line("a3", 2), line("a4", 5), line("a5", 6)},
			b: {line("b1", 2), line("b2", 2), line("b3", 3), line("b4", 6), line("b5", 6), line("b6", 7)},
		}},
		clock: &fixedClock{now: start().Add(time.Minute)},
	}
}

// merged is every line of newFixture, oldest first: lines of one time go by data source.
func merged() []string {
	return []string{"a1", "a2", "a3", "b1", "b2", "b3", "a4", "a5", "b4", "b5", "b6"}
}

func (f *fixture) service(t *testing.T, o logqueryservice.Options) *logqueryservice.Sessions {
	t.Helper()
	o.Clock = f.clock
	s, err := logqueryservice.NewSessions(logqueryservice.Deps{Authorizer: f.authorizer, Logs: f.logs, Replicas: f.replicas}, o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func userContext() context.Context {
	u := requestctx.ActorUser{ID: entity.NewID[entity.UserKind](uuid.MustParse("0192a000-0000-7000-8000-000000000001")), Role: rbac.User}
	return requestctx.WithActor(context.Background(), requestctx.UserActor(u, u))
}

func sessionScope() sessionlog.Scope {
	return sessionlog.Scope{Kind: sessionlog.ScopeSession, ID: uuid.MustParse("0192a000-0000-7000-8000-000000000002")}
}

func bodies(lines []sessionlog.Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Body)
	}
	return out
}

// readAll reads page after page with the cursor of the last line and calls between before each
// page but the first.
func readAll(t *testing.T, s *logqueryservice.Sessions, in sessionlog.Input, between func()) []string {
	t.Helper()
	var out []string
	for range 100 {
		page, err := s.ScopedQuery(userContext(), sessionScope(), in)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, bodies(page.Lines)...)
		if !page.HasNextPage {
			return out
		}
		in.Cursor = page.Lines[len(page.Lines)-1].Cursor
		between()
	}
	t.Fatal("the pages do not end")
	return nil
}

func TestPagesOfTwoDataSources(t *testing.T) {
	newest := merged()
	slices.Reverse(newest)
	for _, order := range []logquery.Order{logquery.OldestFirst, logquery.NewestFirst} {
		want := merged()
		if order == logquery.NewestFirst {
			want = newest
		}
		for limit := 1; limit <= len(want)+1; limit++ {
			for _, most := range []int{0, 2} {
				f := newFixture()
				f.logs.most = most
				got := readAll(t, f.service(t, logqueryservice.Options{}), sessionlog.Input{Order: order, Limit: &limit}, func() {})
				if !slices.Equal(got, want) {
					t.Fatalf("%s, limit %d, most %d: got %v, want %v", order, limit, most, got, want)
				}
			}
		}
	}
}

func TestNewestFirstTakesNoNewLine(t *testing.T) {
	f := newFixture()
	limit := 3
	added := 100
	got := readAll(t, f.service(t, logqueryservice.Options{}), sessionlog.Input{Order: logquery.NewestFirst, Limit: &limit}, func() {
		added++
		f.clock.now = start().Add(time.Duration(added+60) * time.Second)
		f.logs.lines[f.a] = append(f.logs.lines[f.a], line(fmt.Sprintf("new%d", added), added))
	})
	want := merged()
	slices.Reverse(want)
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNoLineWithinTheIngestDelay(t *testing.T) {
	f := newFixture()
	f.clock.now = start().Add(13 * time.Second)
	page, err := f.service(t, logqueryservice.Options{IngestDelay: 10 * time.Second}).ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
	if err != nil {
		t.Fatal(err)
	}
	if want := merged()[:6]; !slices.Equal(bodies(page.Lines), want) {
		t.Errorf("got %v, want %v", bodies(page.Lines), want)
	}
}

func TestSessionDefaults(t *testing.T) {
	f := newFixture()
	main := entity.NewFieldID[entity.KernelKind](uuid.MustParse("0192a000-0000-7000-8000-000000000003"))
	created, ended := start(), start().Add(4*time.Second)
	f.authorizer.decided.Grant.Defaults = &sessionlog.SessionDefaults{
		MainKernels: []entity.KernelID{main}, CreatedAt: created, EndedAt: &ended,
	}
	s := f.service(t, logqueryservice.Options{EndGrace: 2 * time.Second})
	page, err := s.ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
	if err != nil {
		t.Fatal(err)
	}
	if want := merged()[:10]; !slices.Equal(bodies(page.Lines), want) {
		t.Errorf("got %v, want %v", bodies(page.Lines), want)
	}
	if got := f.logs.queries[0].Filter.Kernels; !slices.Equal(got, []entity.KernelID{main}) {
		t.Errorf("kernels %v, want the main kernel", got)
	}
	if got := f.logs.queries[0].Filter.Since; got == nil || !got.Equal(created) {
		t.Errorf("since %v, want the creation %v", got, created)
	}

	since, kernel := start().Add(time.Second), entity.NewFieldID[entity.KernelKind](uuid.MustParse("0192a000-0000-7000-8000-000000000004"))
	in := sessionlog.Input{Filter: logquery.Filter{Since: &since, Kernels: []entity.KernelID{kernel}}}
	f.logs.queries = nil
	if _, err := s.ScopedQuery(userContext(), sessionScope(), in); err != nil {
		t.Fatal(err)
	}
	if got := f.logs.queries[0].Filter; !got.Since.Equal(since) || !slices.Equal(got.Kernels, in.Filter.Kernels) {
		t.Errorf("filter %+v, want the input", got)
	}
}

// The end of a session changes between pages: it is set when the session ends and cleared when
// it restarts. The start, the creation, does not.
func TestPagesWhileTheSessionEndsAndRestarts(t *testing.T) {
	newest := merged()
	slices.Reverse(newest)
	ended := start().Add(7 * time.Second)
	for _, order := range []logquery.Order{logquery.OldestFirst, logquery.NewestFirst} {
		for _, first := range []*time.Time{nil, &ended} {
			f := newFixture()
			main := entity.NewFieldID[entity.KernelKind](uuid.MustParse("0192a000-0000-7000-8000-000000000003"))
			defaults := &sessionlog.SessionDefaults{MainKernels: []entity.KernelID{main}, CreatedAt: start(), EndedAt: first}
			f.authorizer.decided.Grant.Defaults = defaults
			limit := 2
			// With a short grace the end of the session is the upper bound of a page once it ended.
			o := logqueryservice.Options{EndGrace: time.Nanosecond}
			got := readAll(t, f.service(t, o), sessionlog.Input{Order: order, Limit: &limit}, func() {
				if defaults.EndedAt == nil {
					defaults.EndedAt = &ended
				} else {
					defaults.EndedAt = nil
				}
			})
			want := merged()
			if order == logquery.NewestFirst {
				want = newest
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s, ended at first %v: got %v, want %v", order, first != nil, got, want)
			}
		}
	}
}

func TestLinesWithNoTime(t *testing.T) {
	unknown := logquery.Line{Body: "a2", Position: logquery.Position("a2")}
	for order, want := range map[logquery.Order][]string{
		logquery.OldestFirst: {"a2", "a1", "b1", "a3"},
		logquery.NewestFirst: {"a2", "a3", "b1", "a1"},
	} {
		for limit := 1; limit <= len(want); limit++ {
			f := newFixture()
			f.logs.lines = map[datasourceentity.DataSourceID][]logquery.Line{
				f.a: {line("a1", 1), unknown, line("a3", 3)},
				f.b: {line("b1", 2)},
			}
			got := readAll(t, f.service(t, logqueryservice.Options{}), sessionlog.Input{Order: order, Limit: &limit}, func() {})
			if !slices.Equal(got, want) {
				t.Errorf("%s, limit %d: got %v, want %v", order, limit, got, want)
			}
		}
	}
}

func TestRefusalsQueryNoStore(t *testing.T) {
	tooMany, unreadable := 11, logquery.NoStore(errors.New("the secret cannot be read"))
	for _, c := range []struct {
		name  string
		setup func(*fixture)
		in    sessionlog.Input
		want  errcode.Kind
	}{
		{"the decision refuses", func(f *fixture) { f.authorizer.err = sessionlog.Forbidden() }, sessionlog.Input{}, errcode.Forbidden},
		{"no data source", func(f *fixture) { f.authorizer.decided.Sources = nil }, sessionlog.Input{}, errcode.Unavailable},
		{"a data source cannot be used", func(f *fixture) { f.authorizer.decided.Sources[1].Err = unreadable }, sessionlog.Input{}, errcode.Unavailable},
		{"too many lines", func(*fixture) {}, sessionlog.Input{Limit: &tooMany}, errcode.InvalidInput},
		{"too many sessions", func(f *fixture) {
			f.authorizer.decided.Grant = sessionlog.Grant{Partial: true, Sessions: make([]entity.SessionID, 3)}
		}, sessionlog.Input{}, errcode.InvalidInput},
		{"too many sessions and deployments", func(f *fixture) {
			f.authorizer.decided.Grant = sessionlog.Grant{
				Partial: true, Sessions: make([]entity.SessionID, 2), PartialDeployments: true, Deployments: make([]entity.DeploymentID, 1),
			}
		}, sessionlog.Input{}, errcode.InvalidInput},
	} {
		f := newFixture()
		c.setup(f)
		s := f.service(t, logqueryservice.Options{MaxLines: 10, MaxSessions: 2})
		if _, err := s.ScopedQuery(userContext(), sessionScope(), c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %s", c.name, err, c.want)
		}
		if len(f.logs.queries) != 0 {
			t.Errorf("%s: a store was queried", c.name)
		}
	}
}

func TestRefusedAndNoUser(t *testing.T) {
	f := newFixture()
	f.authorizer.err = sessionlog.Forbidden()
	s := f.service(t, logqueryservice.Options{})
	if _, err := s.AdminQuery(userContext(), sessionlog.Input{}); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("got %v, want Forbidden", err)
	}
	if _, err := s.AdminQuery(t.Context(), sessionlog.Input{}); !errors.Is(err, errcode.Unauthorized) {
		t.Errorf("got %v, want Unauthorized", err)
	}
	if len(f.logs.queries) != 0 {
		t.Error("a store was queried")
	}
}

func TestSomeSessionsWithNoneIsEmpty(t *testing.T) {
	f := newFixture()
	f.authorizer.decided = datasource.DecidedSources[sessionlog.Grant]{Grant: sessionlog.Grant{Partial: true, PartialDeployments: true}}
	page, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
	if err != nil || len(page.Lines) != 0 || page.HasNextPage || len(f.logs.queries) != 0 {
		t.Errorf("got %+v, %v and %d queries, want an empty result and no query", page, err, len(f.logs.queries))
	}
}

// With no readable session, the replicas without a session of every or of some deployments are
// still queried.
func TestNoReadableSessionQueriesTheReadableDeployments(t *testing.T) {
	for name, grant := range map[string]sessionlog.Grant{
		"every deployment": {Partial: true},
		"some deployments": {Partial: true, PartialDeployments: true, Deployments: make([]entity.DeploymentID, 2)},
	} {
		f := newFixture()
		f.authorizer.decided.Grant = grant
		s := f.service(t, logqueryservice.Options{MaxSessions: 2})
		if _, err := s.ScopedQuery(userContext(), sessionScope(), sessionlog.Input{}); err != nil || len(f.logs.queries) == 0 {
			t.Errorf("%s: got %v and %d queries, want a query", name, err, len(f.logs.queries))
		}
	}
}

func TestSessionWithNoMainKernelIsEmpty(t *testing.T) {
	f := newFixture()
	f.authorizer.decided.Grant.Defaults = &sessionlog.SessionDefaults{CreatedAt: start()}
	page, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
	if err != nil || len(page.Lines) != 0 || page.HasNextPage || len(f.logs.queries) != 0 {
		t.Errorf("got %+v, %v and %d queries, want an empty result and no query", page, err, len(f.logs.queries))
	}
}

// The store gets an order. A cursor of a query with no order reads on with oldest first.
func TestOrderLeftOut(t *testing.T) {
	f := newFixture()
	s := f.service(t, logqueryservice.Options{})
	limit := 1
	page, err := s.ScopedQuery(userContext(), sessionScope(), sessionlog.Input{Limit: &limit})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.logs.queries[0].Order; got != logquery.OldestFirst {
		t.Errorf("order %q, want oldest_first", got)
	}
	in := sessionlog.Input{Order: logquery.OldestFirst, Limit: &limit, Cursor: page.Lines[0].Cursor}
	next, err := s.ScopedQuery(userContext(), sessionScope(), in)
	if err != nil || !slices.Equal(bodies(next.Lines), []string{"a2"}) {
		t.Errorf("got %v and %v, want a2", bodies(next.Lines), err)
	}
}

func TestOneStoreFails(t *testing.T) {
	f := newFixture()
	f.logs.failing = f.b
	page, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
	if !errors.Is(err, errcode.BadGateway) || len(page.Lines) != 0 {
		t.Errorf("got %v and %d lines, want BadGateway and none", err, len(page.Lines))
	}
}

func TestPageLimits(t *testing.T) {
	for _, c := range []struct {
		name    string
		options logqueryservice.Options
		want    int
	}{
		{"default lines", logqueryservice.Options{DefaultLines: 4}, 4},
		{"bytes of the bodies", logqueryservice.Options{MaxResponseBytes: 5}, 2},
		{"one line over the bytes", logqueryservice.Options{MaxResponseBytes: 1}, 1},
	} {
		f := newFixture()
		page, err := f.service(t, c.options).ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(bodies(page.Lines), merged()[:c.want]) || !page.HasNextPage {
			t.Errorf("%s: got %v, want the first %d and a next page", c.name, bodies(page.Lines), c.want)
		}
	}
}

func TestTimeAndConcurrencyLimits(t *testing.T) {
	f := newFixture()
	f.logs.block, f.logs.release = make(chan struct{}, 1), make(chan struct{})
	slow := f.service(t, logqueryservice.Options{Timeout: time.Nanosecond})
	_, err := slow.ScopedQuery(userContext(), sessionScope(), sessionlog.Input{})
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "time limit") {
		t.Errorf("got %v, want the time limit", err)
	}
	<-f.logs.block

	s := f.service(t, logqueryservice.Options{MaxConcurrent: 1})
	first := &blocked{done: make(chan error, 1)}
	first.start(userContext(), s)
	<-f.logs.block
	if _, err := s.ScopedQuery(userContext(), sessionScope(), sessionlog.Input{}); !errors.Is(err, errcode.TooManyRequests) {
		t.Errorf("got %v, want TooManyRequests", err)
	}
	close(f.logs.release)
	<-f.logs.block
	if err := <-first.done; err != nil {
		t.Errorf("the first query: %v", err)
	}
}

// blocked is a query that runs beside the test.
type blocked struct{ done chan error }

func (b *blocked) start(ctx context.Context, s *logqueryservice.Sessions) {
	go func() {
		_, err := s.ScopedQuery(ctx, sessionScope(), sessionlog.Input{})
		b.done <- err
	}()
}

func TestCursorWithAnUpperBoundOutOfRange(t *testing.T) {
	f := newFixture()
	s := f.service(t, logqueryservice.Options{})
	limit := 1
	in := sessionlog.Input{Order: logquery.NewestFirst, Limit: &limit}
	page, err := s.ScopedQuery(userContext(), sessionScope(), in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := base64.RawURLEncoding.DecodeString(page.Lines[0].Cursor)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(b), `"u":"2027`, `"u":"0000`, 1)
	in.Cursor = base64.RawURLEncoding.EncodeToString([]byte(changed))
	if _, err := s.ScopedQuery(userContext(), sessionScope(), in); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("got %v, want InvalidInput", err)
	}
}
