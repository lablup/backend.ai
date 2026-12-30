package deployment_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestMountPermissionNames(t *testing.T) {
	for name, want := range map[string]string{"read_only": deployment.MountReadOnly, "READ_ONLY": deployment.MountReadOnly, "read_write": deployment.MountReadWrite} {
		got, ok := deployment.MountPermissionOf(name)
		if !ok || got != want {
			t.Fatalf("MountPermissionOf(%q) = %q, %v, want %q", name, got, ok, want)
		}
		if back := deployment.MountPermissionName(got); back != "read_only" && back != "read_write" {
			t.Fatalf("name of %q = %q", got, back)
		}
	}
	if _, ok := deployment.MountPermissionOf("ro"); ok {
		t.Fatal("the stored value is not an API name")
	}
}

func TestClusterModeNames(t *testing.T) {
	for name, want := range map[string]deployment.ClusterMode{"single_node": deployment.ClusterSingleNode, "MULTI_NODE": deployment.ClusterMultiNode} {
		got, ok := deployment.ClusterModeOf(name)
		if !ok || got != want {
			t.Fatalf("ClusterModeOf(%q) = %q, %v, want %q", name, got, ok, want)
		}
	}
	if deployment.ClusterModeName(deployment.ClusterSingleNode) != "single_node" {
		t.Fatal("the API name has an underscore")
	}
	if _, ok := deployment.ClusterModeOf("cluster"); ok {
		t.Fatal("an unknown name is not a cluster mode")
	}
}

func TestRuleUpdateApply(t *testing.T) {
	two, five := int32(2), int32(5)
	low := "0.5"
	cur := deployment.AutoScalingRule{MinThreshold: &low, StepSize: 1, CooldownSeconds: 60, MinReplicas: &two, MaxReplicas: &five}
	t.Run("a field left out stays", func(t *testing.T) {
		got, err := deployment.RuleUpdate{StepSize: &two}.Apply(cur)
		if err != nil || got.StepSize != 2 || got.MinReplicas == nil || *got.MinReplicas != 2 {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("null clears a bound", func(t *testing.T) {
		got, err := deployment.RuleUpdate{MaxReplicas: deployment.Nullable[int32]{Set: true, Null: true}}.Apply(cur)
		if err != nil || got.MaxReplicas != nil {
			t.Fatalf("got %+v, %v", got, err)
		}
	})
	t.Run("a bound over the other is invalid", func(t *testing.T) {
		_, err := deployment.RuleUpdate{MinReplicas: deployment.Nullable[int32]{Set: true, Value: 9}}.Apply(cur)
		wantInvalid(t, err)
	})
	t.Run("a step of zero is invalid", func(t *testing.T) {
		zero := int32(0)
		_, err := deployment.RuleUpdate{StepSize: &zero}.Apply(cur)
		wantInvalid(t, err)
	})
}

func wantInvalid(t *testing.T, err error) {
	t.Helper()
	ec, ok := err.(*errcode.Error)
	if !ok || ec.Kind != errcode.InvalidInput {
		t.Fatalf("err = %v, want invalid input", err)
	}
}

func TestWeightChangeCheck(t *testing.T) {
	ready := deployment.WeightChange{Strategy: deployment.StrategyCanary, Desired: deployment.DesiredReady, IsTarget: true, State: deployment.GroupReady}
	if err := ready.Check(); err != nil {
		t.Fatalf("a ready target group of a canary takes a weight: %v", err)
	}
	for name, mod := range map[string]func(*deployment.WeightChange){
		"terminated": func(w *deployment.WeightChange) { w.Desired = deployment.DesiredTerminated },
		"not target": func(w *deployment.WeightChange) { w.IsTarget = false },
		"not ready":  func(w *deployment.WeightChange) { w.State = deployment.GroupDeploying },
		"rolling":    func(w *deployment.WeightChange) { w.Strategy = deployment.StrategyRolling },
		"auto promote": func(w *deployment.WeightChange) {
			w.Strategy, w.Settings = deployment.StrategyBlueGreen, []byte(`{"auto_promote":true}`)
		},
	} {
		w := ready
		mod(&w)
		err := w.Check()
		if ec, ok := err.(*errcode.Error); !ok || ec.Kind != errcode.Conflict {
			t.Fatalf("%s: err = %v, want a conflict", name, err)
		}
	}
}

func TestRevisionPorts(t *testing.T) {
	http := func(port int32) deployment.Port { return deployment.Port{Port: port, Protocol: deployment.PortHTTP} }
	ports := []deployment.Port{http(8000)}
	text, zero := "", 0.0
	for name, c := range map[string]struct {
		in deployment.RevisionInput
		ok bool
	}{
		"ports, health check and metrics": {deployment.RevisionInput{Ports: []deployment.Port{http(1), http(65535)}, HealthCheck: &deployment.HealthCheckInput{Port: 1}, MetricsEndpoint: &deployment.MetricsEndpoint{Port: 65535, Path: "/metrics"}}, true},
		"a port of 0":                     {deployment.RevisionInput{Ports: []deployment.Port{http(0)}}, false},
		"a port over 65535":               {deployment.RevisionInput{Ports: []deployment.Port{http(65536)}}, false},
		"a port named twice":              {deployment.RevisionInput{Ports: []deployment.Port{http(80), http(80)}}, false},
		"an unknown protocol":             {deployment.RevisionInput{Ports: []deployment.Port{{Port: 80, Protocol: "pty"}}}, false},
		"a health check of no port":       {deployment.RevisionInput{Ports: ports, HealthCheck: &deployment.HealthCheckInput{Port: 8001}}, false},
		"a metrics endpoint of no port":   {deployment.RevisionInput{Ports: ports, MetricsEndpoint: &deployment.MetricsEndpoint{Port: 8001, Path: "/m"}}, false},
		"an empty health check path":      {deployment.RevisionInput{Ports: ports, HealthCheck: &deployment.HealthCheckInput{Port: 8000, Path: &text}}, false},
		"an interval of 0":                {deployment.RevisionInput{Ports: ports, HealthCheck: &deployment.HealthCheckInput{Port: 8000, Interval: &zero}}, false},
	} {
		err := c.in.Validate(errcode.Create)
		if c.ok && err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !c.ok && !errors.Is(err, errcode.InvalidInput) {
			t.Fatalf("%s = %v, want InvalidInput", name, err)
		}
	}
}

func TestNamesModel(t *testing.T) {
	if (deployment.RevisionInput{ModelDefinition: []byte("null")}).NamesModel() {
		t.Fatal("a null model definition names no model")
	}
	if !(deployment.RevisionInput{ModelDefinition: []byte(`{}`)}).NamesModel() {
		t.Fatal("a model definition names a model")
	}
}

func TestValidateTheFrontendsOfACreate(t *testing.T) {
	create := func(frontends []deployment.FrontendInput) error {
		return deployment.CreateInput{Name: "web", Frontends: frontends}.Validate()
	}
	if err := create([]deployment.FrontendInput{}); err != nil {
		t.Fatalf("an empty list = %v", err)
	}
	if err := create([]deployment.FrontendInput{{TargetPort: 8000}}); err != nil {
		t.Fatalf("a list = %v", err)
	}
	wantInvalid(t, create(make([]deployment.FrontendInput, deployment.MaxFrontends+1)))
	var fields entityext.FieldErrors
	err := create([]deployment.FrontendInput{{TargetPort: 8000}, {TargetPort: 65536}})
	if !errors.As(err, &fields) || fields[0].Path != "ingress_frontends[1].target_port" {
		t.Fatalf("err = %v", err)
	}
}

func TestAComponentTakesNoIngressFrontends(t *testing.T) {
	project := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	for _, kind := range []deployment.DeploymentGroupComponentKind{deployment.ComponentDeployment, deployment.ComponentModelDeployment} {
		err := deployment.AddDeploymentGroupComponentInput{Component: deployment.DeploymentGroupComponentInput{
			Name: "web", Kind: kind, Create: deployment.CreateInput{ProjectID: project, Name: "web", Frontends: []deployment.FrontendInput{}},
		}}.Validate()
		ec, ok := errors.AsType[*errcode.Error](err)
		if !ok || ec.Kind != errcode.InvalidInput || !strings.Contains(ec.Msg, "ingressFrontends") {
			t.Fatalf("%s: err = %v", kind, err)
		}
	}
}
