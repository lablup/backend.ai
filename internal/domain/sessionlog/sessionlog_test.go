package sessionlog_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
	deploymententity "github.com/lablup/backend.ai/internal/domain/entity/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/logquery"
	"github.com/lablup/backend.ai/internal/domain/sessionlog"
)

func TestInputRejectsStartAfterEnd(t *testing.T) {
	since := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	until := since.Add(-time.Second)
	err := sessionlog.Input{Filter: logquery.Filter{Since: &since, Until: &until}}.Validate()
	if !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("got %v, want InvalidInput", err)
	}
	if err := (sessionlog.Input{Filter: logquery.Filter{Since: &since, Until: &since}}).Validate(); err != nil {
		t.Fatalf("one instant: %v", err)
	}
}

func TestInputRejectsTimeOutsideTheStorableYears(t *testing.T) {
	late := time.Date(9999, 12, 31, 23, 59, 59, 0, time.FixedZone("", -3600))
	early := time.Date(1, 1, 1, 0, 0, 0, 0, time.FixedZone("", 3600))
	for _, f := range []logquery.Filter{{Since: &late}, {Until: &late}, {Since: &early}, {Until: &early}} {
		if err := (sessionlog.Input{Filter: f}).Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%v: got %v, want InvalidInput", f, err)
		}
	}
}

func TestCursorOfOtherConditionsIsInvalid(t *testing.T) {
	since := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	until := since.Add(time.Hour)
	kernel := entity.NewFieldID[entity.KernelKind](uuid.Must(uuid.NewV7()))
	source := entity.NewID[datasourceentity.Kind](uuid.Must(uuid.NewV7()))
	scope := sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.Must(uuid.NewV7())}
	in := sessionlog.Input{Filter: logquery.Filter{
		Since: &since, Until: &until, Kernels: []entity.KernelID{kernel}, Stream: logquery.StreamStdout, Contains: "error",
	}}
	positions := sessionlog.Positions{source: logquery.Position{0, 1, 0xff}}
	state := sessionlog.CursorState{Positions: positions, UpperBound: &until}
	text, err := sessionlog.EncodeCursor(scope, in, state)
	if err != nil {
		t.Fatal(err)
	}
	in.Cursor = text

	same := in
	limit := 5
	local := since.In(time.FixedZone("", 3600))
	same.Limit, same.Order, same.Filter.Since = &limit, logquery.OldestFirst, &local
	got, err := sessionlog.DecodeCursor(scope, same)
	if err != nil || !reflect.DeepEqual(got, state) {
		t.Fatalf("same conditions: got %v, %v", got, err)
	}

	other := until.Add(time.Second)
	changes := map[string]func(*sessionlog.Scope, *sessionlog.Input){
		"scope kind": func(s *sessionlog.Scope, _ *sessionlog.Input) { s.Kind = sessionlog.ScopeDomain },
		"scope id":   func(s *sessionlog.Scope, _ *sessionlog.Input) { s.ID = uuid.Must(uuid.NewV7()) },
		"since":      func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Filter.Since = nil },
		"until":      func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Filter.Until = &other },
		"kernels":    func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Filter.Kernels = nil },
		"stream":     func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Filter.Stream = logquery.StreamStderr },
		"contains":   func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Filter.Contains = "warn" },
		"order":      func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Order = logquery.NewestFirst },
		"not base64": func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Cursor = "!" },
		"not json":   func(_ *sessionlog.Scope, in *sessionlog.Input) { in.Cursor = "AAAA" },
	}
	for name, change := range changes {
		s, changed := scope, in
		change(&s, &changed)
		if _, err := sessionlog.DecodeCursor(s, changed); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: got %v, want InvalidInput", name, err)
		}
	}
}

func TestConditionsOfTheGlobalScopeLeaveOutNodeLines(t *testing.T) {
	got := sessionlog.Conditions(sessionlog.Scope{Kind: sessionlog.ScopeGlobal}, sessionlog.Grant{})
	want := []logquery.Condition{{Label: logquery.LabelProject, Present: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestConditionsOfAUserThatReadsNoSession(t *testing.T) {
	scope := sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.Must(uuid.NewV7())}
	got := sessionlog.Conditions(scope, sessionlog.Grant{Partial: true, PartialDeployments: true})
	want := []logquery.Condition{
		{Label: logquery.LabelProject, Values: []string{scope.ID.String()}},
		{Label: logquery.LabelSession, Values: []string{uuid.Nil.String()}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestConditionsLimitToTheReadableSessionsAndDeployments(t *testing.T) {
	scope := sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.Must(uuid.NewV7())}
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	deployment := entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7()))
	project := logquery.Condition{Label: logquery.LabelProject, Values: []string{scope.ID.String()}}
	someSessions := logquery.Condition{Label: logquery.LabelSession, Values: []string{session.String()}}
	everySession := logquery.Condition{Label: logquery.LabelSession, Present: true}
	someDeployments := logquery.Condition{Label: logquery.LabelSessionlessDeployment, Values: []string{deployment.String()}}
	everyDeployment := logquery.Condition{Label: logquery.LabelSessionlessDeployment, Present: true}
	noSession := logquery.Condition{Label: logquery.LabelSession, Values: []string{uuid.Nil.String()}}
	either := func(a, b logquery.Condition) []logquery.Condition {
		a.Or = &b
		return []logquery.Condition{a}
	}
	sessions, deployments := []entity.SessionID{session}, []entity.DeploymentID{deployment}
	for name, tc := range map[string]struct {
		grant sessionlog.Grant
		want  []logquery.Condition
	}{
		"every session, every deployment": {sessionlog.Grant{}, nil},
		"every session, some deployments": {
			sessionlog.Grant{PartialDeployments: true, Deployments: deployments},
			either(everySession, someDeployments),
		},
		"every session, no deployment": {
			sessionlog.Grant{PartialDeployments: true},
			[]logquery.Condition{everySession},
		},
		"some sessions, every deployment": {
			sessionlog.Grant{Partial: true, Sessions: sessions},
			either(someSessions, everyDeployment),
		},
		"some sessions, some deployments": {
			sessionlog.Grant{Partial: true, Sessions: sessions, PartialDeployments: true, Deployments: deployments},
			either(someSessions, someDeployments),
		},
		"some sessions, no deployment": {
			sessionlog.Grant{Partial: true, Sessions: sessions, PartialDeployments: true},
			[]logquery.Condition{someSessions},
		},
		"no session, every deployment": {sessionlog.Grant{Partial: true}, []logquery.Condition{everyDeployment}},
		"no session, some deployments": {
			sessionlog.Grant{Partial: true, PartialDeployments: true, Deployments: deployments},
			[]logquery.Condition{someDeployments},
		},
		"nothing": {sessionlog.Grant{Partial: true, PartialDeployments: true}, []logquery.Condition{noSession}},
	} {
		want := append([]logquery.Condition{project}, tc.want...)
		if got := sessionlog.Conditions(scope, tc.grant); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}

func TestConditionsNarrowToTheReplicas(t *testing.T) {
	scope := sessionlog.Scope{Kind: sessionlog.ScopeDeployment, ID: uuid.Must(uuid.NewV7())}
	session := entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7()))
	deployment := logquery.Condition{Label: logquery.LabelDeployment, Values: []string{scope.ID.String()}}
	sessions := logquery.Condition{Label: logquery.LabelSession, Values: []string{session.String()}}
	runtimes := logquery.Condition{Label: logquery.LabelRuntime, Values: []string{"pod"}}
	either := sessions
	either.Or = &runtimes
	for name, c := range map[string]struct {
		targets sessionlog.ReplicaTargets
		want    logquery.Condition
	}{
		"of a session and without one": {sessionlog.ReplicaTargets{Sessions: []entity.SessionID{session}, RuntimeIDs: []string{"pod"}}, either},
		"of a session":                 {sessionlog.ReplicaTargets{Sessions: []entity.SessionID{session}}, sessions},
		"without a session":            {sessionlog.ReplicaTargets{RuntimeIDs: []string{"pod"}}, runtimes},
		"no line": {sessionlog.ReplicaTargets{},
			logquery.Condition{Label: logquery.LabelSession, Values: []string{uuid.Nil.String()}}},
	} {
		got := sessionlog.Conditions(scope, sessionlog.Grant{Replicas: &c.targets})
		if want := []logquery.Condition{deployment, c.want}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}

func TestACursorIsOfItsReplicas(t *testing.T) {
	scope := sessionlog.Scope{Kind: sessionlog.ScopeDeployment, ID: uuid.Must(uuid.NewV7())}
	a := entity.NewID[deploymententity.ReplicaKind](uuid.Must(uuid.NewV7()))
	b := entity.NewID[deploymententity.ReplicaKind](uuid.Must(uuid.NewV7()))
	in := sessionlog.Input{Replicas: []deploymententity.ReplicaID{a, b}}
	cursor, err := sessionlog.EncodeCursor(scope, in, sessionlog.CursorState{})
	if err != nil {
		t.Fatal(err)
	}
	same := sessionlog.Input{Replicas: []deploymententity.ReplicaID{b, a, b}, Cursor: cursor}
	if _, err := sessionlog.DecodeCursor(scope, same); err != nil {
		t.Errorf("the same replicas: %v", err)
	}
	for _, replicas := range [][]deploymententity.ReplicaID{nil, {a}} {
		if _, err := sessionlog.DecodeCursor(scope, sessionlog.Input{Replicas: replicas, Cursor: cursor}); err == nil {
			t.Errorf("replicas %v: no error", replicas)
		}
	}
}
