package deploymentrevisionpreset_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func valid() deploymentrevisionpreset.CreateInput {
	return deploymentrevisionpreset.CreateInput{Name: "small", Slots: []deploymentrevisionpreset.Slot{{Name: "cpu", Quantity: "1.5"}}}
}

func TestCreateInputChecks(t *testing.T) {
	long := strings.Repeat("a", deploymentrevisionpreset.MaxNameLength+1)
	zero := int32(0)
	for name, mutate := range map[string]func(*deploymentrevisionpreset.CreateInput){
		"an empty name":               func(in *deploymentrevisionpreset.CreateInput) { in.Name = "" },
		"a long name":                 func(in *deploymentrevisionpreset.CreateInput) { in.Name = long },
		"a cluster size of 0":         func(in *deploymentrevisionpreset.CreateInput) { in.ClusterSize = &zero },
		"environ that is a list":      func(in *deploymentrevisionpreset.CreateInput) { in.Environ = json.RawMessage(`["a"]`) },
		"environ of a number":         func(in *deploymentrevisionpreset.CreateInput) { in.Environ = json.RawMessage(`{"a": 1}`) },
		"a slot of 0":                 func(in *deploymentrevisionpreset.CreateInput) { in.Slots[0].Quantity = "0" },
		"a negative slot":             func(in *deploymentrevisionpreset.CreateInput) { in.Slots[0].Quantity = "-1" },
		"a slot that is not a number": func(in *deploymentrevisionpreset.CreateInput) { in.Slots[0].Quantity = "many" },
		"too many fraction digits":    func(in *deploymentrevisionpreset.CreateInput) { in.Slots[0].Quantity = "1.1234567" },
		"a slot named twice": func(in *deploymentrevisionpreset.CreateInput) {
			in.Slots = append(in.Slots, deploymentrevisionpreset.Slot{Name: "cpu", Quantity: "1"})
		},
		"a model definition without a service": func(in *deploymentrevisionpreset.CreateInput) {
			in.ModelDefinition = json.RawMessage(`{"models": [{"name": "m"}]}`)
		},
		"a model definition with an unknown key": func(in *deploymentrevisionpreset.CreateInput) {
			in.ModelDefinition = json.RawMessage(`{"models": [{"service": {"nope": 1}}]}`)
		},
		"a negative replica count": func(in *deploymentrevisionpreset.CreateInput) {
			n := int32(-1)
			in.Defaults.ReplicaCount = &n
		},
		"an unknown strategy": func(in *deploymentrevisionpreset.CreateInput) {
			s := "all-at-once"
			in.Defaults.Strategy = &s
		},
		"a canary weight over 100": func(in *deploymentrevisionpreset.CreateInput) {
			s := deploymentrevisionpreset.StrategyCanary
			in.Defaults.Strategy = &s
			in.Defaults.StrategySettings = json.RawMessage(`{"step_weight": 101}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			in := valid()
			mutate(&in)
			if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("Validate = %v, want InvalidInput", err)
			}
		})
	}
	if err := valid().Validate(); err != nil {
		t.Fatalf("a valid input = %v", err)
	}
}

func TestAModelDefinitionOfAServiceIsValid(t *testing.T) {
	in := valid()
	in.ModelDefinition = json.RawMessage(`{"models": [{"name": "m", "model_path": "/models", "service": {"port": 8000, "start_command": ["run"], "health_check": {"path": "/health"}}}]}`)
	if err := in.Validate(); err != nil {
		t.Fatalf("Validate = %v", err)
	}
}

func TestStrategySettingsAreCheckedByStrategy(t *testing.T) {
	good := map[string]string{
		deploymentrevisionpreset.StrategyRolling:   `{"max_surge": {"percent": 0.25}, "max_unavailable": {"count": 1}}`,
		deploymentrevisionpreset.StrategyBlueGreen: `{"auto_promote": true, "promote_delay_seconds": 30}`,
		deploymentrevisionpreset.StrategyCanary:    `{"step_weight": 10, "step_interval_seconds": 60}`,
	}
	for strategy, settings := range good {
		if err := deploymentrevisionpreset.CheckStrategy(errcode.Create, strategy, json.RawMessage(settings)); err != nil {
			t.Errorf("%s %s = %v", strategy, settings, err)
		}
	}
	bad := map[string]string{
		deploymentrevisionpreset.StrategyRolling:   `{"max_surge": {"count": 0}, "max_unavailable": {"count": 0}}`,
		deploymentrevisionpreset.StrategyBlueGreen: `{"auto_promote": "yes"}`,
		deploymentrevisionpreset.StrategyCanary:    `{"max_surge": 1}`,
	}
	for strategy, settings := range bad {
		if err := deploymentrevisionpreset.CheckStrategy(errcode.Create, strategy, json.RawMessage(settings)); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s %s = %v, want InvalidInput", strategy, settings, err)
		}
	}
}

func TestUpdateInput(t *testing.T) {
	if !(deploymentrevisionpreset.UpdateInput{}).IsEmpty() {
		t.Error("the zero input changes a field")
	}
	if (deploymentrevisionpreset.UpdateInput{Description: patch.Null[string]()}).IsEmpty() {
		t.Error("a null description changes nothing")
	}
	s := deploymentrevisionpreset.StrategyCanary
	in := deploymentrevisionpreset.UpdateInput{Defaults: deploymentrevisionpreset.UpdateDefaults{Strategy: &s}}
	if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a new strategy without settings = %v, want InvalidInput", err)
	}
	strategy, settings := (deploymentrevisionpreset.UpdateInput{Defaults: deploymentrevisionpreset.UpdateDefaults{StrategySettings: json.RawMessage(`{"a":1}`)}}).
		EffectiveStrategy(deploymentrevisionpreset.StrategyRolling, json.RawMessage(`{}`))
	if strategy != deploymentrevisionpreset.StrategyRolling || string(settings) != `{"a":1}` {
		t.Errorf("EffectiveStrategy = %s %s", strategy, settings)
	}
}

func TestCheckValueByType(t *testing.T) {
	id := entity.NewID[entity.RuntimeVariantPresetKind](uuid.Must(uuid.NewV7()))
	cases := []struct {
		valueType, value string
		ok               bool
	}{
		{"str", "anything", true}, {"int", "12", true}, {"int", "1.5", false}, {"float", "1.5", true}, {"float", "x", false},
		{"bool", "true", true}, {"bool", "yes", false}, {"flag", "false", true}, {"flag", "1", false},
	}
	for _, c := range cases {
		err := deploymentrevisionpreset.CheckValue(errcode.Create, id, c.valueType, c.value)
		if (err == nil) != c.ok {
			t.Errorf("%s %q = %v, want ok %v", c.valueType, c.value, err, c.ok)
		}
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := entity.NewID[entity.DeploymentPresetKind](uuid.Must(uuid.NewV7()))
	if err := deploymentrevisionpreset.ValidateBulkIDs(errcode.Purge, nil); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("no id = %v", err)
	}
	if err := deploymentrevisionpreset.ValidateBulkIDs(errcode.Purge, []entity.DeploymentPresetID{id, id}); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a repeated id = %v", err)
	}
	if err := deploymentrevisionpreset.ValidateBulkIDs(errcode.Purge, []entity.DeploymentPresetID{id}); err != nil {
		t.Errorf("one id = %v", err)
	}
}
