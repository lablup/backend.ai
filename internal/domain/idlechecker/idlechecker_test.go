package idlechecker_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/idlechecker"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func registry(t *testing.T) *entityext.Registry[idlechecker.Spec] {
	t.Helper()
	r, err := idlechecker.NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A setting that does not fit the shape of its type is invalid input, the 400 of a create.
func TestRegistryValidatesSettingsPerType(t *testing.T) {
	r := registry(t)
	cases := []struct {
		name     string
		typ      string
		settings string
		valid    bool
	}{
		{"lifetime", idlechecker.TypeSessionLifetime, `{"max_lifetime_seconds": 3600}`, true},
		{"lifetime zero", idlechecker.TypeSessionLifetime, `{"max_lifetime_seconds": 0}`, false},
		{"lifetime missing key", idlechecker.TypeSessionLifetime, `{}`, false},
		{"lifetime unknown key", idlechecker.TypeSessionLifetime, `{"max_lifetime_seconds": 1, "x": 1}`, false},
		{"lifetime wrong type", idlechecker.TypeSessionLifetime, `{"max_lifetime_seconds": "3600"}`, false},
		{"lifetime another kind's key", idlechecker.TypeSessionLifetime, `{"max_network_inactivity_seconds": 60}`, false},
		{"network", idlechecker.TypeNetworkTimeout, `{"max_network_inactivity_seconds": 60}`, true},
		{"network negative", idlechecker.TypeNetworkTimeout, `{"max_network_inactivity_seconds": -1}`, false},
		{"utilization", idlechecker.TypeUtilization, `{"max_underutilized_duration_seconds": 600, "threshold": "0.5"}`, true},
		{"utilization with labels", idlechecker.TypeUtilization,
			`{"max_underutilized_duration_seconds": 600, "threshold": "5", "filter_labels": [{"key": "a", "value": "b"}], "group_labels": ["g"]}`, true},
		{"utilization bad threshold", idlechecker.TypeUtilization, `{"max_underutilized_duration_seconds": 600, "threshold": "high"}`, false},
		{"utilization duplicate filter key", idlechecker.TypeUtilization,
			`{"max_underutilized_duration_seconds": 600, "threshold": "5", "filter_labels": [{"key": "a", "value": "1"}, {"key": "a", "value": "2"}]}`, false},
		{"utilization bad metric name", idlechecker.TypeUtilization,
			`{"max_underutilized_duration_seconds": 600, "threshold": "5", "filter_labels": [{"key": "container_metric_name", "value": "a b"}]}`, false},
		{"utilization good metric name", idlechecker.TypeUtilization,
			`{"max_underutilized_duration_seconds": 600, "threshold": "5", "filter_labels": [{"key": "container_metric_name", "value": "cpu_util:rate-5m"}]}`, true},
		{"not an object", idlechecker.TypeSessionLifetime, `[1]`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := r.Validate(errcode.Create, entityext.Name(c.typ), json.RawMessage(c.settings), nil)
			switch {
			case c.valid && err != nil:
				t.Fatalf("Validate = %v, want nil", err)
			case !c.valid && !errors.Is(err, errcode.InvalidInput):
				t.Fatalf("Validate = %v, want InvalidInput", err)
			}
		})
	}
}

func TestRegistryRefusesAnUnknownType(t *testing.T) {
	r := registry(t)
	if _, err := r.Validate(errcode.Create, "no_such_type", json.RawMessage(`{}`), nil); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("Validate = %v, want InvalidInput", err)
	}
	if err := r.CheckChange(nil, "no_such_type", false); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("CheckChange = %v, want InvalidInput", err)
	}
}

func TestRegistryListsTheThreeTypes(t *testing.T) {
	got := registry(t).List(false)
	want := []string{idlechecker.TypeNetworkTimeout, idlechecker.TypeSessionLifetime, idlechecker.TypeUtilization}
	if len(got) != len(want) {
		t.Fatalf("List = %d types, want %d", len(got), len(want))
	}
	names := map[string]bool{}
	for _, d := range got {
		names[string(d.Name)] = true
		if len(d.SettingsSchema) == 0 {
			t.Errorf("%s has no settings schema", d.Name)
		}
	}
	for _, n := range want {
		if !names[n] {
			t.Errorf("type %s is missing", n)
		}
	}
}

func utilization(t *testing.T, labels string) entityext.Settings {
	t.Helper()
	r := registry(t)
	s, err := r.Validate(errcode.Create, idlechecker.TypeUtilization, json.RawMessage(
		`{"max_underutilized_duration_seconds": 60, "threshold": "1", `+labels+`}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCheckUtilizationLabels(t *testing.T) {
	s := utilization(t, `"filter_labels": [{"key": "a", "value": "1"}], "group_labels": ["g"]`)
	cases := []struct {
		name          string
		filter, group []string
		ok            bool
	}{
		{"the preset declares none", nil, nil, true},
		{"the preset declares both", []string{"a", "b"}, []string{"g", "h"}, true},
		{"a filter label the preset does not declare", []string{"b"}, nil, false},
		{"a group label the preset does not declare", nil, []string{"h"}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := idlechecker.CheckUtilizationLabels(errcode.Create, s, c.filter, c.group)
			if c.ok != (err == nil) {
				t.Fatalf("CheckUtilizationLabels = %v, ok %v", err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("error = %v, want InvalidInput", err)
			}
		})
	}
}

func TestPresetIsNeededForUtilizationOnly(t *testing.T) {
	cases := []struct {
		typ       string
		hasPreset bool
		ok        bool
	}{
		{idlechecker.TypeUtilization, true, true},
		{idlechecker.TypeUtilization, false, false},
		{idlechecker.TypeSessionLifetime, false, true},
		{idlechecker.TypeSessionLifetime, true, false},
		{idlechecker.TypeNetworkTimeout, true, false},
	}
	for _, c := range cases {
		err := idlechecker.CheckPresetFor(errcode.Create, c.typ, c.hasPreset)
		if c.ok != (err == nil) {
			t.Errorf("CheckPresetFor(%s, %v) = %v", c.typ, c.hasPreset, err)
		}
	}
}

func validCreate() idlechecker.CreateInput {
	return idlechecker.CreateInput{
		Name: "lifetime", Type: idlechecker.TypeSessionLifetime, Settings: []byte(`{"max_lifetime_seconds": 60}`),
		TargetSessionTypes: []string{idlechecker.SessionInteractive}, InitialGracePeriodSeconds: 0,
	}
}

func TestCreateInputValidate(t *testing.T) {
	if err := validCreate().Validate(); err != nil {
		t.Fatalf("a valid input: %v", err)
	}
	mutations := map[string]func(*idlechecker.CreateInput){
		"empty name":            func(in *idlechecker.CreateInput) { in.Name = "" },
		"long name":             func(in *idlechecker.CreateInput) { in.Name = strings.Repeat("a", idlechecker.MaxNameLength+1) },
		"empty type":            func(in *idlechecker.CreateInput) { in.Type = "" },
		"no session type":       func(in *idlechecker.CreateInput) { in.TargetSessionTypes = nil },
		"unknown session type":  func(in *idlechecker.CreateInput) { in.TargetSessionTypes = []string{"gpu"} },
		"repeated session type": func(in *idlechecker.CreateInput) { in.TargetSessionTypes = []string{"batch", "batch"} },
		"negative grace":        func(in *idlechecker.CreateInput) { in.InitialGracePeriodSeconds = -1 },
		"huge grace":            func(in *idlechecker.CreateInput) { in.InitialGracePeriodSeconds = 1 << 40 },
		"preset on a lifetime checker": func(in *idlechecker.CreateInput) {
			id := entity.NewID[entity.MetricPresetKind](uuid.Must(uuid.NewV7()))
			in.MetricPresetID = &id
		},
		"utilization without a preset": func(in *idlechecker.CreateInput) { in.Type = idlechecker.TypeUtilization },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			in := validCreate()
			mutate(&in)
			if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("Validate = %v, want InvalidInput", err)
			}
		})
	}
}

func TestUpdateInputValidate(t *testing.T) {
	if !(idlechecker.UpdateInput{}).IsEmpty() {
		t.Error("the zero input is not empty")
	}
	ok := []idlechecker.UpdateInput{
		{Name: patch.Set("n")},
		{Description: patch.Null[string]()},
		{MetricPresetID: patch.Null[entity.MetricPresetID]()},
		{Type: patch.Set(idlechecker.TypeNetworkTimeout), Settings: patch.Set([]byte(`{}`))},
	}
	for i, in := range ok {
		if err := in.Validate(); err != nil {
			t.Errorf("input %d: %v", i, err)
		}
	}
	bad := map[string]idlechecker.UpdateInput{
		"null name":               {Name: patch.Null[string]()},
		"null settings":           {Settings: patch.Null[[]byte]()},
		"a type without settings": {Type: patch.Set(idlechecker.TypeNetworkTimeout)},
		"empty name":              {Name: patch.Set("")},
		"no session type":         {TargetSessionTypes: patch.Set([]string{})},
		"negative grace":          {InitialGracePeriodSeconds: patch.Set(-1)},
	}
	for name, in := range bad {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: Validate = %v, want InvalidInput", name, err)
		}
	}
}

func TestBulkPairValidation(t *testing.T) {
	a := entity.NewID[entity.IdleCheckerKind](uuid.Must(uuid.NewV7()))
	scope := uuid.Must(uuid.NewV7())
	p := idlechecker.Pair{ScopeType: idlechecker.ScopeProject, ScopeID: scope, IdleCheckerID: a}
	if err := idlechecker.ValidatePairs(errcode.Update, []idlechecker.Pair{p}); err != nil {
		t.Fatal(err)
	}
	for name, pairs := range map[string][]idlechecker.Pair{
		"none":     nil,
		"repeated": {p, p},
		"too many": make([]idlechecker.Pair, idlechecker.MaxBulkItems+1),
	} {
		if err := idlechecker.ValidatePairs(errcode.Update, pairs); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: %v, want InvalidInput", name, err)
		}
	}
	if err := idlechecker.ValidateBulkIDs(errcode.Purge, []entity.IdleCheckerID{a, a}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("repeated id: %v, want InvalidInput", err)
	}
	sp := idlechecker.SessionPair{SessionID: entity.NewID[entity.SessionKind](uuid.Must(uuid.NewV7())), IdleCheckerID: a}
	if err := idlechecker.ValidateSessionPairs(errcode.Update, []idlechecker.SessionPair{sp, sp}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("repeated session pair: %v, want InvalidInput", err)
	}
}

func TestPairEnds(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	checker := entity.NewID[entity.IdleCheckerKind](uuid.Must(uuid.NewV7()))
	p := idlechecker.Pair{ScopeType: idlechecker.ScopeResourceGroup, ScopeID: id, IdleCheckerID: checker}
	ends := p.Ends()
	if ends[0].Type != entity.Type("resource_group") || ends[0].UUID != id || ends[1] != checker.Runtime() {
		t.Fatalf("Ends = %+v", ends)
	}
}

func TestOperationsAreDecidedOnTheRightEntity(t *testing.T) {
	for _, st := range idlechecker.ScopeTypes() {
		if got := idlechecker.UnlinkOperation(st).EntityType; got != st.EntityType() {
			t.Errorf("unlink %s asks %s", st, got)
		}
		if got := idlechecker.EnableOperation(st).EntityType; got != st.EntityType() {
			t.Errorf("enable %s asks %s", st, got)
		}
		if got := idlechecker.PartialBulkDisableOperation(st).EntityType; got != st.EntityType() {
			t.Errorf("bulk disable %s asks %s", st, got)
		}
	}
	if got := idlechecker.ExcludeSessionChecksOperation().EntityType; got != (entity.SessionKind{}).Type() {
		t.Errorf("exclude asks %s", got)
	}
}
