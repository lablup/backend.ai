package sessionlog_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	datasourceentity "github.com/lablup/backend.ai/internal/domain/entity/datasource"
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

func TestConditionsOfTheGlobalScopeReadOnlySessionLines(t *testing.T) {
	got := sessionlog.Conditions(sessionlog.Scope{Kind: sessionlog.ScopeGlobal}, sessionlog.Grant{})
	want := []logquery.Condition{{Label: logquery.LabelSession, Present: true}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestConditionsOfAUserThatReadsNoSession(t *testing.T) {
	scope := sessionlog.Scope{Kind: sessionlog.ScopeProject, ID: uuid.Must(uuid.NewV7())}
	got := sessionlog.Conditions(scope, sessionlog.Grant{Partial: true})
	want := []logquery.Condition{
		{Label: logquery.LabelProject, Values: []string{scope.ID.String()}},
		{Label: logquery.LabelSession, Values: []string{uuid.Nil.String()}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
