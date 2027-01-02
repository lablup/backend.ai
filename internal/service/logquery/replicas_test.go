package logqueryservice_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/replicagroup"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
	logqueryservice "github.com/lablup/backend.ai/internal/service/logquery"
)

func replicaID() deploymententity.ReplicaID {
	return entity.NewID[deploymententity.ReplicaKind](uuid.Must(uuid.NewV7()))
}

// replicaLines are the lines of two replicas without a session, one of a session, one of a
// replica that is not recorded, in one data source.
type replicaLines struct {
	*fixture
	first, second, ofSession deploymententity.ReplicaID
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
		Sessions: map[entity.SessionID]deploymententity.ReplicaID{session: out.ofSession},
		Pods: map[sessionlog.PodKey]deploymententity.ReplicaID{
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
	none := deploymententity.ReplicaID{}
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
	in := sessionlog.Input{Limit: &limit, Replicas: []deploymententity.ReplicaID{f.first, f.first}}
	first, err := s.ScopedQuery(userContext(), deploymentScope(), in)
	if err != nil {
		t.Fatal(err)
	}
	in.Cursor = first.Lines[0].Cursor
	if _, err := s.ScopedQuery(userContext(), deploymentScope(), in); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.authorizer.request.Replicas, []deploymententity.ReplicaID{f.first}) {
		t.Errorf("replicas = %v", f.authorizer.request.Replicas)
	}
	want := logquery.Condition{Label: logquery.LabelRuntime, Values: []string{"pod-1"}}
	for _, q := range f.logs.queries {
		last := q.Conditions[len(q.Conditions)-1]
		if last.Label != want.Label || !slices.Equal(last.Values, want.Values) {
			t.Errorf("conditions = %+v", q.Conditions)
		}
	}
	in.Replicas = []deploymententity.ReplicaID{f.second}
	_, err = s.ScopedQuery(userContext(), deploymentScope(), in)
	wantCode(t, err, "session-log_read_bad-request")
}

func TestReplicasWithNothingToReadGiveNoLine(t *testing.T) {
	f := newReplicaLines()
	f.authorizer.decided.Grant.Replicas = &sessionlog.ReplicaTargets{}
	got, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), deploymentScope(),
		sessionlog.Input{Replicas: []deploymententity.ReplicaID{replicaID()}})
	if err != nil || len(got.Lines) != 0 || got.HasNextPage || len(f.logs.queries) != 0 {
		t.Fatalf("got %+v, %v, queries %+v", got, err, f.logs.queries)
	}
}

func TestMoreReplicasThanTheIDLimitAreInvalid(t *testing.T) {
	f := newReplicaLines()
	_, err := f.service(t, logqueryservice.Options{MaxSessions: 1}).ScopedQuery(userContext(), deploymentScope(),
		sessionlog.Input{Replicas: []deploymententity.ReplicaID{replicaID(), replicaID()}})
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
		f.replicas.found.Sessions = map[entity.SessionID]deploymententity.ReplicaID{session: replica}
		got, err := f.service(t, logqueryservice.Options{}).ScopedQuery(userContext(), sessionScope(),
			sessionlog.Input{Replicas: []deploymententity.ReplicaID{replica}})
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
		sessionlog.Input{Replicas: []deploymententity.ReplicaID{f.ofSession}}); err != nil {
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
