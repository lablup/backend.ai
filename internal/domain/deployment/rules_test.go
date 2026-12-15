package deployment_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestUpdateInputValidate(t *testing.T) {
	tests := map[string]struct {
		in      deployment.UpdateInput
		invalid bool
	}{
		"empty":                     {in: deployment.UpdateInput{}},
		"name":                      {in: deployment.UpdateInput{Name: patch.Set("web")}},
		"blank name":                {in: deployment.UpdateInput{Name: patch.Set("   ")}, invalid: true},
		"long name":                 {in: deployment.UpdateInput{Name: patch.Set(strings.Repeat("a", 257))}, invalid: true},
		"null name":                 {in: deployment.UpdateInput{Name: patch.Null[string]()}, invalid: true},
		"negative replica count":    {in: deployment.UpdateInput{ReplicaCount: patch.Set(int32(-1))}, invalid: true},
		"zero replica count":        {in: deployment.UpdateInput{ReplicaCount: patch.Set(int32(0))}},
		"zero history limit":        {in: deployment.UpdateInput{RevisionHistoryLimit: patch.Set(int32(0))}, invalid: true},
		"zero timeout":              {in: deployment.UpdateInput{DeployingTimeoutSecs: patch.Set(int32(0))}, invalid: true},
		"unknown policy":            {in: deployment.UpdateInput{AgentSelectionPolicy: patch.Set(deployment.AgentSelectionPolicy("any"))}, invalid: true},
		"strategy without settings": {in: deployment.UpdateInput{Strategy: patch.Set("canary")}, invalid: true},
		"strategy with settings": {in: deployment.UpdateInput{
			Strategy:         patch.Set("canary"),
			StrategySettings: patch.Set(json.RawMessage(`{}`)),
		}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := tc.in.Validate()
			if (err != nil) != tc.invalid {
				t.Fatalf("Validate() = %v, want invalid %v", err, tc.invalid)
			}
		})
	}
}

func TestUpdateInputIsEmpty(t *testing.T) {
	if !(deployment.UpdateInput{}).IsEmpty() {
		t.Fatal("the zero input is empty")
	}
	if (deployment.UpdateInput{OpenToPublic: patch.Set(true)}).IsEmpty() {
		t.Fatal("an input with a field is not empty")
	}
}

func TestCheckUpdatable(t *testing.T) {
	if err := deployment.CheckUpdatable(deployment.DesiredReady); err != nil {
		t.Fatalf("ready deployment: %v", err)
	}
	err := deployment.CheckUpdatable(deployment.DesiredTerminated)
	var e *errcode.Error
	if !asError(err, &e) || e.Kind != errcode.Conflict {
		t.Fatalf("terminated deployment: %v, want a conflict", err)
	}
}

func TestCheckStrategy(t *testing.T) {
	tests := map[string]struct {
		strategy string
		settings string
		invalid  bool
	}{
		"rolling defaults":           {"rolling", ``, false},
		"rolling null":               {"rolling", `null`, true},
		"value null":                 {"canary", `{"step_weight":null}`, true},
		"count null":                 {"rolling", `{"max_surge":{"count":null}}`, true},
		"canary fractional":          {"canary", `{"step_weight":10.5}`, true},
		"canary float form":          {"canary", `{"step_weight":10.0}`, true},
		"seconds fractional":         {"blue_green", `{"promote_delay_seconds":1.5}`, true},
		"count fractional":           {"rolling", `{"max_surge":{"count":1.5}}`, true},
		"rolling count":              {"rolling", `{"max_surge":{"count":1},"max_unavailable":{"percent":0}}`, false},
		"rolling both zero":          {"rolling", `{"max_surge":{"count":0},"max_unavailable":{"count":0}}`, true},
		"rolling both count percent": {"rolling", `{"max_surge":{"count":1,"percent":0.5}}`, true},
		"rolling percent range":      {"rolling", `{"max_surge":{"percent":1.5}}`, true},
		"rolling unknown key":        {"rolling", `{"step_weight":10}`, true},
		"blue green":                 {"blue_green", `{"auto_promote":true,"promote_delay_seconds":5}`, false},
		"blue green negative":        {"blue_green", `{"promote_delay_seconds":-1}`, true},
		"canary":                     {"canary", `{"step_weight":20,"step_interval_seconds":0}`, false},
		"canary weight high":         {"canary", `{"step_weight":101}`, true},
		"canary weight zero":         {"canary", `{"step_weight":0}`, true},
		"unknown strategy":           {"shadow", `{}`, true},
		"not an object":              {"rolling", `[1]`, true},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := deployment.CheckStrategy(errcode.Update, tc.strategy, []byte(tc.settings))
			if (err != nil) != tc.invalid {
				t.Fatalf("CheckStrategy() = %v, want invalid %v", err, tc.invalid)
			}
		})
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := func() entity.DeploymentID { return entity.NewID[entity.DeploymentKind](uuid.Must(uuid.NewV7())) }
	a := id()
	if err := deployment.ValidateBulkIDs(errcode.Update, nil); err == nil {
		t.Fatal("no id is invalid")
	}
	if err := deployment.ValidateBulkIDs(errcode.Update, []entity.DeploymentID{a, a}); err == nil {
		t.Fatal("a repeated id is invalid")
	}
	if err := deployment.ValidateBulkIDs(errcode.Update, []entity.DeploymentID{a, id()}); err != nil {
		t.Fatalf("two ids: %v", err)
	}
	many := make([]entity.DeploymentID, deployment.MaxBulkItems+1)
	for i := range many {
		many[i] = id()
	}
	if err := deployment.ValidateBulkIDs(errcode.Update, many); err == nil {
		t.Fatal("over the limit is invalid")
	}
}

func TestEffectiveStrategy(t *testing.T) {
	in := deployment.UpdateInput{Strategy: patch.Set("canary")}
	if !in.ChangesStrategy() {
		t.Fatal("a strategy is a change")
	}
	s, settings := in.EffectiveStrategy("rolling", []byte(`{"a":1}`))
	if s != "canary" || string(settings) != `{"a":1}` {
		t.Fatalf("EffectiveStrategy() = %q %s", s, settings)
	}
	if (deployment.UpdateInput{}).ChangesStrategy() {
		t.Fatal("no strategy is no change")
	}
}
