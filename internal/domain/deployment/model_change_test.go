package deployment_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestValidateModelRevision(t *testing.T) {
	mount := &deployment.ModelMountInput{VFolderID: entity.NewID[entity.VFolderKind](uuid.Must(uuid.NewV7()))}
	for name, c := range map[string]struct {
		in deployment.RevisionInput
		ok bool
	}{
		"a model folder":     {deployment.RevisionInput{ModelMount: mount}, true},
		"no model folder":    {deployment.RevisionInput{}, false},
		"ports":              {deployment.RevisionInput{ModelMount: mount, Ports: []deployment.Port{{Port: 8000, Protocol: deployment.PortHTTP}}}, false},
		"a health check":     {deployment.RevisionInput{ModelMount: mount, HealthCheck: &deployment.HealthCheckInput{Port: 8000}}, false},
		"a metrics endpoint": {deployment.RevisionInput{ModelMount: mount, MetricsEndpoint: &deployment.MetricsEndpoint{Port: 8000}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.in.ValidateModelRevision(errcode.Update)
			if c.ok != (err == nil) {
				t.Fatalf("err = %v", err)
			}
			if !c.ok {
				wantError(t, err, errcode.InvalidInput)
			}
		})
	}
}

func TestCheckOwnedUpdate(t *testing.T) {
	for name, c := range map[string]struct {
		in deployment.UpdateInput
		ok bool
	}{
		"nothing":                {deployment.UpdateInput{}, true},
		"name":                   {deployment.UpdateInput{Name: patch.Set("x")}, false},
		"strategy":               {deployment.UpdateInput{Strategy: patch.Set("rolling")}, false},
		"strategy settings":      {deployment.UpdateInput{StrategySettings: patch.Set(json.RawMessage(`{}`))}, false},
		"revision history limit": {deployment.UpdateInput{RevisionHistoryLimit: patch.Set(int32(1))}, false},
		"deploying timeout":      {deployment.UpdateInput{DeployingTimeoutSecs: patch.Set(int32(1))}, false},
		"tags":                   {deployment.UpdateInput{Tags: patch.Set([]string{"a"})}, true},
		"open to public":         {deployment.UpdateInput{OpenToPublic: patch.Set(true)}, true},
		"route port":             {deployment.UpdateInput{RoutePort: patch.Null[int32]()}, true},
		"replica count":          {deployment.UpdateInput{ReplicaCount: patch.Set(int32(1))}, true},
		"agent selection":        {deployment.UpdateInput{AgentSelectionPolicy: patch.Set(deployment.AgentSelectionPreferred)}, true},
		"allowed and refused":    {deployment.UpdateInput{ReplicaCount: patch.Set(int32(1)), Name: patch.Set("x")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			err := deployment.CheckOwnedUpdate(c.in)
			if c.ok != (err == nil) {
				t.Fatalf("err = %v", err)
			}
			if !c.ok {
				wantError(t, err, errcode.Conflict)
			}
		})
	}
}

func TestCheckPurgeable(t *testing.T) {
	for _, state := range []deployment.State{deployment.StatePending, deployment.StateTerminating, deployment.StateTerminated} {
		err := deployment.CheckPurgeable(state)
		if (err == nil) != (state == deployment.StateTerminated) {
			t.Errorf("CheckPurgeable(%s) = %v", state, err)
		}
	}
}

func TestCheckPurgeableModel(t *testing.T) {
	for _, state := range []deployment.State{
		deployment.StatePending, deployment.StateDeploying, deployment.StateRollingBack,
		deployment.StateReady, deployment.StateTerminating, deployment.StateTerminated,
	} {
		err := deployment.CheckPurgeableModel(state)
		if state == deployment.StateTerminated {
			if err != nil {
				t.Fatalf("%s: %v", state, err)
			}
			continue
		}
		wantError(t, err, errcode.Conflict)
	}
}

func wantError(t *testing.T, err error, kind errcode.Kind) {
	t.Helper()
	if got, ok := errcode.KindOf(err); !ok || got != kind {
		t.Fatalf("err = %v, want %v", err, kind)
	}
}

func TestAHealthCheckOrAMetricsEndpointWithAModelAsksForTheModelDefinition(t *testing.T) {
	for name, revision := range map[string]deployment.RevisionInput{
		"health check":     {ModelMount: &deployment.ModelMountInput{}, HealthCheck: &deployment.HealthCheckInput{Port: 1}},
		"metrics endpoint": {ModelMount: &deployment.ModelMountInput{}, MetricsEndpoint: &deployment.MetricsEndpoint{Port: 1, Path: "/metrics"}},
	} {
		for path, err := range map[string]error{
			"create":             deployment.CreateInput{Revision: revision}.ValidateModel(),
			"add revision":       deployment.AddRevisionInput{Revision: revision}.Validate(),
			"add model revision": deployment.AddModelRevisionInput{Revision: revision}.Validate(),
		} {
			if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "model definition") {
				t.Errorf("%s, %s = %v, want InvalidInput that names the model definition", name, path, err)
			}
		}
	}
}
