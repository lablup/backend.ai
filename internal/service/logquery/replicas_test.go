package logqueryservice_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/datasource"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
	logqueryservice "github.com/lablup/backend.ai/internal/service/logquery"
)

func replicaID() replicagroup.ReplicaID {
	return entity.NewID[replicagroup.ReplicaKind](uuid.Must(uuid.NewV7()))
}

// replicaLines are the lines of two replicas without a session, one of a session, one of a
// replica that is not recorded, in one data source.
type replicaLines struct {
	*fixture
	first, second, ofSession replicagroup.ReplicaID
}

func newReplicaLines() replicaLines {
	f := newFixture()
	group := entity.NewID[replicagroup.ReplicaGroupKind](uuid.Must(uuid.NewV7()))
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	out := replicaLines{fixture: f, first: replicaID(), second: replicaID(), ofSession: replicaID()}
	pod := func(body string, second int, runtime string) logquery.Line {
		l := line(body, second)
		l.ReplicaGroupID, l.RuntimeID = group, runtime
		return l
	}
	ofSession := line("session", 5)
	ofSession.SessionID = session
	f.logs.lines[f.a] = []logquery.Line{
		pod("first-1", 1, "pod-1"), pod("second-1", 2, "pod-2"), pod("first-2", 3, "pod-1"),
		pod("unknown", 4, "pod-3"), ofSession,
	}
	delete(f.logs.lines, f.b)
	f.replicas.found = sessionlog.LineReplicas{
		Sessions: map[entity.SessionID]replicagroup.ReplicaID{session: out.ofSession},
		Pods: map[sessionlog.PodKey]replicagroup.ReplicaID{
			{Group: group, RuntimeID: "pod-1"}: out.first,
			{Group: group, RuntimeID: "pod-2"}: out.second,
		},
	}
	return out
}

func deploymentScope() sessionlog.Scope {
	return sessionlog.Scope{Kind: sessionlog.ScopeDeployment, ID: uuid.MustParse("0192a000-0000-7000-8000-000000000003")}
}

func replicasOf(lines []sessionlog.Line) []string {
	var out []string
	for _, l := range lines {
		out = append(out, fmt.Sprintf("%s=%s", l.Body, l.ReplicaID))
	}
	return out
}

func TestTheLinesOfAPageTellTheirReplicasWithOneRead(t *testing.T) {
	f := newReplicaLines()
	got, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), deploymentScope(), sessionlog.Input{})
	if err != nil {
		t.Fatal(err)
	}
	none := replicagroup.ReplicaID{}
	want := []string{
		"first-1=" + f.first.String(), "second-1=" + f.second.String(), "first-2=" + f.first.String(),
		"unknown=" + none.String(), "session=" + f.ofSession.String(),
	}
	if !slices.Equal(replicasOf(got.Lines), want) {
		t.Errorf("got %v, want %v", replicasOf(got.Lines), want)
	}
	if len(f.replicas.reads) != 1 || len(f.replicas.reads[0].Pods) != 3 || len(f.replicas.reads[0].Sessions) != 1 {
		t.Errorf("reads = %+v", f.replicas.reads)
	}
}

func TestAPageWithNoLineReadsNoReplica(t *testing.T) {
	f := newReplicaLines()
	delete(f.logs.lines, f.a)
	got, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), deploymentScope(), sessionlog.Input{})
	if err != nil || len(got.Lines) != 0 || len(f.replicas.reads) != 0 {
		t.Fatalf("got %+v, %v, reads %+v", got, err, f.replicas.reads)
	}
}

func TestTheReplicasOfAQueryAreAConditionOfEveryPage(t *testing.T) {
	f := newReplicaLines()
	f.authorizer.decided.Grant.Replicas = &sessionlog.ReplicaTargets{RuntimeIDs: []string{"pod-1"}}
	s := f.service(t, logqueryservice.Options{})
	limit := 1
	in := sessionlog.Input{Limit: &limit, Replicas: []replicagroup.ReplicaID{f.first, f.first}}
	first, err := s.ScopedQuery(userContext(), deploymentScope(), in)
	if err != nil {
		t.Fatal(err)
	}
	in.Cursor = first.Lines[0].Cursor
	if _, err := s.ScopedQuery(userContext(), deploymentScope(), in); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.authorizer.request.Replicas, []replicagroup.ReplicaID{f.first}) {
		t.Errorf("replicas = %v", f.authorizer.request.Replicas)
	}
	want := logquery.Condition{Label: logquery.LabelRuntime, Values: []string{"pod-1"}}
	for _, q := range f.logs.queries {
		last := q.Conditions[len(q.Conditions)-1]
		if last.Label != want.Label || !slices.Equal(last.Values, want.Values) {
			t.Errorf("conditions = %+v", q.Conditions)
		}
	}
	in.Replicas = []replicagroup.ReplicaID{f.second}
	_, err = s.ScopedQuery(userContext(), deploymentScope(), in)
	wantCode(t, err, "session-log_read_bad-request")
}

// Replicas that are not recorded add the condition no line meets: the stores are queried and give
// none, and a stored output is not answered.
func TestReplicasWithNothingToReadGiveNoLine(t *testing.T) {
	in := sessionlog.Input{Replicas: []replicagroup.ReplicaID{replicaID()}}
	f := newFixture()
	f.authorizer.decided.Sources = f.authorizer.decided.Sources[:1]
	f.authorizer.decided.Grant.Replicas = &sessionlog.ReplicaTargets{}
	logs := labelledLogs{{line("served", 1), map[string]string{logquery.LabelSession: uuid.Must(uuid.NewV7()).String()}}}
	s, err := logqueryservice.NewSessions(logqueryservice.Deps{Authorizer: f.authorizer, Logs: logs, Replicas: f.replicas},
		logqueryservice.Options{Clock: f.clock})
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.ScopedQuery(userContext(), deploymentScope(), in)
	if err != nil || len(got.Lines) != 0 || got.HasNextPage {
		t.Fatalf("the stores: got %+v, %v", got, err)
	}

	f = newFixture()
	f.authorizer.decided.Grant = sessionlog.Grant{
		Replicas: &sessionlog.ReplicaTargets{},
		Stored:   []sessionlog.StoredLog{{Kernel: entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7())), Content: []byte("stored\n")}},
	}
	got, err = f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(), in)
	if err != nil || len(got.Lines) != 0 || got.HasNextPage || len(f.logs.queries) != 0 {
		t.Fatalf("the stored output: got %+v, %v, queries %+v", got, err, f.logs.queries)
	}
}

// A replica that is not recorded and one the user cannot read answer the same, so that the answer
// does not tell whether a replica exists.
func TestUnknownAndUnreadableReplicasAnswerTheSame(t *testing.T) {
	deployment := func() entity.DeploymentID { return entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())) }
	project := sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.Must(uuid.NewV7())}
	kernel := entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7()))
	for name, c := range map[string]struct {
		arrange      func(*fixture)
		options      logqueryservice.Options
		storedCursor bool
	}{
		"sessions and deployments over the limit": {
			arrange: func(f *fixture) {
				f.authorizer.decided.Grant = sessionlog.Grant{
					Partial: true, PartialDeployments: true, Deployments: []entity.DeploymentID{deployment(), deployment()},
				}
			},
			options: logqueryservice.Options{MaxSessions: 1},
		},
		"a cursor with a position of a stored output": {arrange: func(*fixture) {}, storedCursor: true},
		"no data source": {arrange: func(f *fixture) { f.authorizer.decided.Sources = nil }},
	} {
		var answers []string
		for _, targets := range []sessionlog.ReplicaTargets{{}, {RuntimeIDs: []string{"pod-of-another"}}} {
			f := newFixture()
			c.arrange(f)
			f.authorizer.decided.Grant.Replicas = &targets
			in := sessionlog.Input{Replicas: []replicagroup.ReplicaID{replicaID()}}
			if c.storedCursor {
				cursor, err := sessionlog.EncodeCursor(project, in, sessionlog.CursorState{Stored: &sessionlog.StoredPosition{Kernel: kernel}})
				if err != nil {
					t.Fatal(err)
				}
				in.Cursor = cursor
			}
			got, err := f.service(t, c.options).ScopedQuery(userContext(), project, in)
			if err == nil {
				t.Fatalf("%s: got %+v, want an error", name, got)
			}
			answers = append(answers, fmt.Sprintf("%+v %v", got, err))
		}
		if answers[0] != answers[1] {
			t.Errorf("%s: unknown %q, unreadable %q", name, answers[0], answers[1])
		}
	}
}

func TestMoreReplicasThanTheIDLimitAreInvalid(t *testing.T) {
	f := newReplicaLines()
	_, err := f.service(t, logqueryservice.Options{MaxSessions: 1}).ScopedQuery(userContext(), deploymentScope(),
		sessionlog.Input{Replicas: []replicagroup.ReplicaID{replicaID(), replicaID()}})
	wantCode(t, err, "session-log_read_bad-request")
}

// A stored output is that of one session: it is answered only when the session is of the replicas.
func TestTheReplicasOfAStoredOutput(t *testing.T) {
	session := entity.NewID[entity.SessionKind](sessionScope().ID)
	replica := replicaID()
	for name, c := range map[string]struct {
		target entity.SessionID
		lines  bool
	}{
		"its replica":     {session, true},
		"another replica": {entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), false},
	} {
		f := newStoredFixture()
		f.authorizer.decided.Grant.Replicas = &sessionlog.ReplicaTargets{Sessions: []entity.SessionID{c.target}}
		f.replicas.found.Sessions = map[entity.SessionID]replicagroup.ReplicaID{session: replica}
		got, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(),
			sessionlog.Input{Replicas: []replicagroup.ReplicaID{replica}})
		if err != nil || (len(got.Lines) > 0) != c.lines {
			t.Fatalf("%s: got %+v, %v", name, got, err)
		}
		for _, l := range got.Lines {
			if l.ReplicaID != replica {
				t.Errorf("%s: replica = %s", name, l.ReplicaID)
			}
		}
	}
}

func wantCode(t *testing.T, err error, want string) {
	t.Helper()
	var e *errcode.Error
	if !errors.As(err, &e) || e.Code() != want {
		t.Fatalf("err = %v, want the error code %s", err, want)
	}
}

// In the scope of a session the replicas narrow the default of the main kernels, they do not
// replace it.
func TestReplicasKeepTheMainKernelDefaultOfASessionScope(t *testing.T) {
	f := newReplicaLines()
	session := entity.NewID[entity.SessionKind](sessionScope().ID)
	main := entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7()))
	f.authorizer.decided.Grant.Defaults = &sessionlog.SessionDefaults{MainKernels: []entity.KernelID{main}, CreatedAt: start()}
	f.authorizer.decided.Grant.Replicas = &sessionlog.ReplicaTargets{Sessions: []entity.SessionID{session}}
	if _, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(),
		sessionlog.Input{Replicas: []replicagroup.ReplicaID{f.ofSession}}); err != nil {
		t.Fatal(err)
	}
	for _, q := range f.logs.queries {
		last := q.Conditions[len(q.Conditions)-1]
		if !slices.Equal(q.Filter.Kernels, []entity.KernelID{main}) || !slices.Equal(last.Values, []string{session.String()}) {
			t.Errorf("query = %+v", q)
		}
	}
	if len(f.logs.queries) == 0 {
		t.Fatal("no store was queried")
	}
}

// A decision refused when the replicas are read fails the whole query. It decides the request the
// log query did.
func TestARefusedReadOfTheReplicasFailsTheQuery(t *testing.T) {
	f := newReplicaLines()
	f.replicas.err = sessionlog.Forbidden()
	got, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), deploymentScope(), sessionlog.Input{})
	wantCode(t, err, "session-log_read_forbidden")
	if len(got.Lines) != 0 || len(f.replicas.requests) != 1 || !reflect.DeepEqual(f.replicas.requests[0], f.authorizer.request) {
		t.Errorf("lines = %+v, requests = %+v", got.Lines, f.replicas.requests)
	}
}

// labelledLogs is a log store that applies the conditions of a query to the labels of its lines.
type labelledLogs []struct {
	line   logquery.Line
	labels map[string]string
}

func (s labelledLogs) Query(_ context.Context, _ datasource.Connection, q logquery.Query) (logquery.Result, error) {
	var out logquery.Result
next:
	for _, l := range s {
		for _, c := range q.Conditions {
			met := false
			for a := &c; a != nil; a = a.Or {
				v := l.labels[a.Label]
				met = met || (a.Present && v != "") || slices.Contains(a.Values, v)
			}
			if !met {
				continue next
			}
		}
		out.Lines = append(out.Lines, l.line)
	}
	return out, nil
}

// A user that reads one of two deployments of a project gets no line of a replica of the other one
// by naming it, and with both named the lines of the readable one.
func TestReplicasDoNotWidenWhatIsReadable(t *testing.T) {
	project := sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.Must(uuid.NewV7())}
	readable := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	hidden := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	of := func(body string, second int, deployment entity.DeploymentID, runtime string) struct {
		line   logquery.Line
		labels map[string]string
	} {
		return struct {
			line   logquery.Line
			labels map[string]string
		}{line(body, second), map[string]string{
			logquery.LabelProject: project.ID.String(), logquery.LabelSessionlessDeployment: deployment.String(),
			logquery.LabelRuntime: runtime,
		}}
	}
	logs := labelledLogs{of("readable", 1, readable, "pod-1"), of("hidden", 2, hidden, "pod-2")}
	for name, c := range map[string]struct {
		runtimes []string
		want     []string
	}{
		"the unreadable one": {[]string{"pod-2"}, nil},
		"both":               {[]string{"pod-1", "pod-2"}, []string{"readable"}},
	} {
		f := newFixture()
		f.authorizer.decided.Sources = f.authorizer.decided.Sources[:1]
		f.authorizer.decided.Grant = sessionlog.Grant{
			Partial: true, PartialDeployments: true, Deployments: []entity.DeploymentID{readable},
			Replicas: &sessionlog.ReplicaTargets{RuntimeIDs: c.runtimes},
		}
		s, err := logqueryservice.NewSessions(logqueryservice.Deps{Authorizer: f.authorizer, Logs: logs, Replicas: f.replicas},
			logqueryservice.Options{Clock: f.clock})
		if err != nil {
			t.Fatal(err)
		}
		got, err := s.ScopedQuery(userContext(), project, sessionlog.Input{Replicas: []replicagroup.ReplicaID{replicaID()}})
		if err != nil || !slices.Equal(bodies(got.Lines), c.want) {
			t.Errorf("%s: got %v, %v, want %v", name, bodies(got.Lines), err, c.want)
		}
	}
}
