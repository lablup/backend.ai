package resolver_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// recipeCase is one value written in a recipe and in the create of the kind.
type recipeCase struct {
	kind   recipe.Kind
	raw    string
	create func() error
}

// domain/recipe cannot import the packages of the creates and repeats their rules; a case
// fails when the two decide a value differently.
func TestRecipeRulesMatchTheCreates(t *testing.T) {
	cases := append(sessionRecipeCases(), deploymentRecipeCases()...)
	cases = append(cases, revisionRecipeCases()...)
	for _, tc := range append(cases, modelRecipeCases()...) {
		_, got := recipe.Parse(tc.kind, []byte(tc.raw))
		want := tc.create()
		if (got == nil) != (want == nil) {
			t.Errorf("%.200s: recipe = %v, create = %v", tc.raw, got, want)
		}
	}
}

// gpuSlotCases are resource lists with each GPU slot alone and beside another one.
func gpuSlotCases() [][]session.SlotInput {
	names := []string{session.SlotCudaMem, session.SlotCudaShares, session.SlotCudaDevice, "cpu"}
	var out [][]session.SlotInput
	for _, name := range names {
		for _, q := range []string{"0", "0.5", "1", "64", "65"} {
			slot := session.SlotInput{SlotName: name, Quantity: q}
			out = append(out, []session.SlotInput{slot})
			for _, other := range names {
				if other != name {
					out = append(out, []session.SlotInput{slot, {SlotName: other, Quantity: "1"}})
				}
			}
		}
	}
	return out
}

// The GPU slots of a recipe are combined as the session create combines them.
func TestRecipeGPURuleMatchesTheCreate(t *testing.T) {
	for _, slots := range gpuSlotCases() {
		converted, createErr := session.ConvertGPUSlots(slots, session.DefaultCudaShareUnitMemory)
		asks := slices.ContainsFunc(converted.Slots, func(s session.SlotInput) bool { return s.SlotName == session.SlotCudaMem })
		items := list(len(slots), func(i int) string {
			return `{"slotName":"` + slots[i].SlotName + `","quantity":"` + slots[i].Quantity + `"}`
		})
		for _, d := range []recipe.DeviceCondition{
			{Type: recipe.ConditionCPU},
			{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: "1g"}},
		} {
			common, err := recipe.Parse(recipe.KindSession, []byte(`{"resources":`+items+`}`))
			if err != nil {
				t.Fatal(err)
			}
			r := recipe.Revision{Common: common, Configurations: []recipe.Configuration{{Name: "a", Condition: d}}}
			fits := asks == (d.Type != recipe.ConditionCPU)
			if got := r.Check(); (got == nil) != (createErr == nil && fits) {
				t.Errorf("%s as %s: recipe = %v, create = %v, asks = %v", items, d.Type, got, createErr, asks)
			}
		}
	}
}

// list is n items of a JSON array, each made from its index.
func list(n int, item func(i int) string) string {
	out := make([]string, n)
	for i := range out {
		out[i] = item(i)
	}
	return "[" + strings.Join(out, ",") + "]"
}

func text(n int) string { return strings.Repeat("a", n) }

func sessionRecipeCases() []recipeCase {
	var out []recipeCase
	add := func(raw string, in session.CreateInput) {
		out = append(out, recipeCase{kind: recipe.KindSession, raw: raw, create: in.Validate})
	}
	group := func(raw string, g session.KernelGroupInput) { add(raw, session.CreateInput{KernelGroup: g}) }
	for _, p := range []int32{0, 1, 1999, 2000, 2001, 2200, 7681, session.MaxPort, session.MaxPort + 1} {
		group(fmt.Sprintf(`{"preopenPorts":[%d]}`, p), session.KernelGroupInput{PreopenPorts: []int32{p}})
	}
	for _, n := range []int{session.MaxBootstrapScriptLength, session.MaxBootstrapScriptLength + 1} {
		script := text(n)
		group(`{"bootstrapScript":"`+script+`"}`, session.KernelGroupInput{BootstrapScript: &script})
	}
	for _, n := range []int{session.MaxEnvironKeyLength, session.MaxEnvironKeyLength + 1} {
		group(`{"environ":[{"key":"`+text(n)+`","value":""}]}`,
			session.KernelGroupInput{Environ: []session.EnvironInput{{Key: text(n)}}})
	}
	for _, n := range []int{session.MaxSlotNameLength, session.MaxSlotNameLength + 1} {
		group(`{"resources":[{"slotName":"`+text(n)+`","quantity":"1"}]}`,
			session.KernelGroupInput{Resources: []session.SlotInput{{SlotName: text(n), Quantity: "1"}}})
	}
	for _, n := range []int32{0, 1, session.MaxClusterSize, session.MaxClusterSize + 1} {
		add(fmt.Sprintf(`{"clusterSize":%d}`, n), session.CreateInput{ClusterSize: &n})
	}
	for _, n := range []int{session.MaxRoleLength, session.MaxRoleLength + 1} {
		add(`{"kernelGroups":[{"role":"main"},{"role":"`+text(n)+`"}]}`,
			session.CreateInput{KernelGroups: []session.KernelGroupInput{{Role: session.MainRole}, {Role: text(n)}}})
	}
	for _, n := range []int{session.MaxTagLength, session.MaxTagLength + 1} {
		tag := text(n)
		add(`{"tag":"`+tag+`"}`, session.CreateInput{Tag: &tag})
	}
	for _, n := range []int32{session.MinTier - 1, session.MinTier, session.MaxTier, session.MaxTier + 1} {
		add(fmt.Sprintf(`{"tier":%d}`, n), session.CreateInput{Tier: &n})
	}
	zero := int32(0)
	for _, quantity := range []string{"-1", "0", "1.5"} {
		group(`{"resources":[{"slotName":"cpu","quantity":"`+quantity+`"}]}`,
			session.KernelGroupInput{Resources: []session.SlotInput{{SlotName: "cpu", Quantity: quantity}}})
	}
	for _, mem := range []string{"1023", "1024", "1025"} {
		shmem := int64(1024)
		group(`{"shmem":{"expr":"1k"},"resources":[{"slotName":"mem","quantity":"`+mem+`"}]}`,
			session.KernelGroupInput{Shmem: &shmem, Resources: []session.SlotInput{{SlotName: "mem", Quantity: mem}}})
	}
	group(`{"resources":[{"slotName":"cpu","quantity":"1"},{"slotName":"cpu","quantity":"1"}]}`,
		session.KernelGroupInput{Resources: []session.SlotInput{{SlotName: "cpu", Quantity: "1"}, {SlotName: "cpu", Quantity: "1"}}})
	group(`{"environ":[{"key":"A","value":""},{"key":"A","value":""}]}`,
		session.KernelGroupInput{Environ: []session.EnvironInput{{Key: "A"}, {Key: "A"}}})
	dest := "/a"
	group(`{"mounts":[{"mountDestination":"/a"},{"mountDestination":"/a"}]}`,
		session.KernelGroupInput{Mounts: []session.MountInput{{MountDestination: &dest}, {MountDestination: &dest}}})
	main := session.KernelGroupInput{Role: session.MainRole}
	add(`{"kernelGroups":[{"role":"sub"}]}`, session.CreateInput{KernelGroups: []session.KernelGroupInput{{Role: "sub"}}})
	add(`{"kernelGroups":[{"role":"main"},{"role":"main"}]}`, session.CreateInput{KernelGroups: []session.KernelGroupInput{main, main}})
	add(`{"kernelGroups":[{"role":"main","replicaCount":0}]}`,
		session.CreateInput{KernelGroups: []session.KernelGroupInput{{Role: session.MainRole, ReplicaCount: &zero}}})
	for _, n := range []int32{session.MaxClusterSize - 1, session.MaxClusterSize} {
		add(fmt.Sprintf(`{"kernelGroups":[{"role":"main"},{"role":"sub","replicaCount":%d}]}`, n),
			session.CreateInput{KernelGroups: []session.KernelGroupInput{main, {Role: "sub", ReplicaCount: &n}}})
	}
	many := session.KernelGroupInput{Mounts: make([]session.MountInput, deployment.MaxMounts+1)}
	group(`{"mounts":`+list(deployment.MaxMounts+1, func(int) string { return "{}" })+`}`, many)
	return out
}

func deploymentRecipeCases() []recipeCase {
	var out []recipeCase
	create := func(raw string, in deployment.CreateInput) {
		in.Name = "n"
		out = append(out, recipeCase{kind: recipe.KindDeployment, raw: raw, create: func() error {
			if err := in.Validate(); err != nil {
				return err
			}
			strategy := deployment.StrategyRolling
			if in.Strategy != nil {
				strategy = *in.Strategy
			}
			return deployment.CheckStrategy(errcode.Create, strategy, in.StrategySettings)
		}})
	}
	revision := func(raw string, r deployment.RevisionInput) {
		create(`{"initialRevision":`+raw+`}`, deployment.CreateInput{Revision: r})
	}
	for _, strategy := range []string{deployment.StrategyRolling, deployment.StrategyBlueGreen, deployment.StrategyCanary, "other"} {
		for _, settings := range []string{
			`{}`, `{"max_surge":{"count":0}}`, `{"max_surge":{"count":0},"max_unavailable":{"count":1}}`,
			`{"max_surge":{"percent":1}}`, `{"max_surge":{"percent":1.5}}`, `{"max_surge":{"count":1,"percent":1}}`,
			`{"auto_promote":true,"promote_delay_seconds":0}`, `{"promote_delay_seconds":-1}`,
			`{"step_weight":100}`, `{"step_weight":101}`, `{"step_interval_seconds":1.5}`, `{"step_weight":null}`,
		} {
			create(`{"strategy":"`+strategy+`","strategySettings":`+settings+`}`,
				deployment.CreateInput{Strategy: &strategy, StrategySettings: []byte(settings)})
		}
	}
	for _, opts := range []string{`{"shmem":"64m"}`, `{"shmem":1024}`, `{"other":"1"}`, `{}`} {
		revision(`{"resourceOpts":`+opts+`}`, deployment.RevisionInput{ResourceOpts: []byte(opts)})
	}
	for _, env := range []string{`{"a-b":""}`, `{"A":null}`, `{"A":1}`} {
		revision(`{"environ":`+env+`}`, deployment.RevisionInput{Environ: []byte(env)})
	}
	ports := []deployment.Port{{Port: 80, Protocol: deployment.PortHTTP}}
	health := func(raw string, h deployment.HealthCheckInput) {
		h.Port = 80
		revision(`{"ports":[{"port":80,"protocol":"HTTP"}],"healthCheck":`+raw+`}`,
			deployment.RevisionInput{Ports: ports, HealthCheck: &h})
	}
	for _, v := range []float64{-1, 0, 0.5} {
		raw := strconv.FormatFloat(v, 'f', -1, 64)
		health(`{"port":80,"interval":`+raw+`}`, deployment.HealthCheckInput{Interval: &v})
		health(`{"port":80,"maxWaitTime":`+raw+`}`, deployment.HealthCheckInput{MaxWaitTime: &v})
		health(`{"port":80,"initialDelay":`+raw+`}`, deployment.HealthCheckInput{InitialDelay: &v})
	}
	for _, v := range []int32{0, 1, 100, 101, 599, 600} {
		health(fmt.Sprintf(`{"port":80,"maxRetries":%d}`, v), deployment.HealthCheckInput{MaxRetries: &v})
		health(fmt.Sprintf(`{"port":80,"expectedStatusCode":%d}`, v), deployment.HealthCheckInput{ExpectedStatusCode: &v})
	}
	for _, n := range []int{0, 1, deployment.MaxURLPathLength, deployment.MaxURLPathLength + 1} {
		path := text(n)
		health(`{"port":80,"path":"`+path+`"}`, deployment.HealthCheckInput{Path: &path})
		revision(`{"ports":[{"port":80,"protocol":"HTTP"}],"metricsEndpoint":{"port":80,"path":"`+path+`"}}`,
			deployment.RevisionInput{Ports: ports, MetricsEndpoint: &deployment.MetricsEndpoint{Port: 80, Path: path}})
	}
	for _, n := range []int{deployment.MaxSlots, deployment.MaxSlots + 1} {
		var slots []deployment.SlotInput
		for i := range n {
			slots = append(slots, deployment.SlotInput{SlotName: strconv.Itoa(i), Quantity: "1"})
		}
		revision(`{"resourceSlots":`+list(n, func(i int) string { return fmt.Sprintf(`{"slotName":"%d","quantity":"1"}`, i) })+`}`,
			deployment.RevisionInput{Slots: slots})
	}
	for _, n := range []int{deployment.MaxMounts, deployment.MaxMounts + 1} {
		revision(`{"mounts":`+list(n, func(int) string { return "{}" })+`}`,
			deployment.RevisionInput{Mounts: make([]deployment.MountInput, n)})
	}
	for _, n := range []int{deployment.MaxBootstrapLength, deployment.MaxBootstrapLength + 1} {
		script := text(n)
		revision(`{"bootstrapScript":"`+script+`"}`, deployment.RevisionInput{BootstrapScript: &script})
	}
	return out
}

func revisionRecipeCases() []recipeCase {
	var out []recipeCase
	create := func(raw string, in deployment.CreateInput) {
		in.Name = "n"
		out = append(out, recipeCase{kind: recipe.KindDeployment, raw: raw, create: in.Validate})
	}
	revision := func(raw string, r deployment.RevisionInput) {
		create(`{"initialRevision":`+raw+`}`, deployment.CreateInput{Revision: r})
	}
	for _, n := range []int32{-1, 0, 1, 65535, 65536} {
		create(fmt.Sprintf(`{"ingressFrontends":[{"targetPort":%d,"ingressGatewayGroupId":"0192a1b2-0000-7000-8000-000000000001"}]}`, n),
			deployment.CreateInput{Frontends: []deployment.FrontendInput{{
				GroupID: entity.NewID[ingressgatewaygroupentity.Kind](uuid.MustParse("0192a1b2-0000-7000-8000-000000000001")), TargetPort: int(n),
			}}})
		create(fmt.Sprintf(`{"replicaCount":%d}`, n), deployment.CreateInput{ReplicaCount: &n})
		create(fmt.Sprintf(`{"revisionHistoryLimit":%d}`, n), deployment.CreateInput{RevisionHistoryLimit: &n})
		revision(fmt.Sprintf(`{"clusterSize":%d}`, n), deployment.RevisionInput{ClusterSize: &n})
		revision(fmt.Sprintf(`{"ports":[{"port":%d,"protocol":"TCP"}]}`, n),
			deployment.RevisionInput{Ports: []deployment.Port{{Port: n, Protocol: deployment.PortTCP}}})
	}
	for _, v := range []float64{-1, 0} {
		revision(fmt.Sprintf(`{"terminationGracePeriod":%v}`, v), deployment.RevisionInput{TerminationGracePeriod: &v})
	}
	for _, n := range []int{deployment.MaxPorts, deployment.MaxPorts + 1} {
		var ports []deployment.Port
		for i := range n {
			ports = append(ports, deployment.Port{Port: int32(i + 1), Protocol: deployment.PortTCP})
		}
		revision(`{"ports":`+list(n, func(i int) string { return fmt.Sprintf(`{"port":%d,"protocol":"TCP"}`, i+1) })+`}`,
			deployment.RevisionInput{Ports: ports})
	}
	twice := deployment.Port{Port: 1, Protocol: deployment.PortTCP}
	revision(`{"ports":[{"port":1,"protocol":"TCP"},{"port":1,"protocol":"TCP"}]}`,
		deployment.RevisionInput{Ports: []deployment.Port{twice, twice}})
	revision(`{"ports":[],"healthCheck":{"port":80}}`,
		deployment.RevisionInput{HealthCheck: &deployment.HealthCheckInput{Port: 80}})
	for _, n := range []int{deployment.MaxMountPathLength, deployment.MaxMountPathLength + 1} {
		path := "/" + text(n-1)
		revision(`{"mounts":[{"mountDestination":"`+path+`"}]}`,
			deployment.RevisionInput{Mounts: []deployment.MountInput{{Destination: &path}}})
		revision(`{"mounts":[{"subpath":"`+path+`"}]}`,
			deployment.RevisionInput{Mounts: []deployment.MountInput{{Subpath: &path}}})
	}
	return out
}

func modelRecipeCases() []recipeCase {
	var out []recipeCase
	add := func(raw string, create func() error) {
		out = append(out, recipeCase{kind: recipe.KindModelDeployment, raw: `{"initialRevision":` + raw + `}`, create: create})
	}
	revision := func(raw string, r deployment.RevisionInput) {
		add(raw, func() error { return r.Validate(errcode.Create) })
	}
	for _, n := range []int{deployment.MaxPresetValues, deployment.MaxPresetValues + 1} {
		var values []deployment.PresetValueInput
		for range n {
			id := entity.NewID[entity.RuntimeVariantPresetKind](uuid.Must(uuid.NewV7()))
			values = append(values, deployment.PresetValueInput{RuntimeVariantPresetID: id})
		}
		revision(`{"presetValues":`+list(n, func(int) string { return `{"value":""}` })+`}`,
			deployment.RevisionInput{PresetValues: values})
	}
	for _, n := range []int{deployment.MaxDefinitionPath, deployment.MaxDefinitionPath + 1} {
		path := text(n)
		revision(`{"modelMountConfig":{"definitionPath":"`+path+`"}}`,
			deployment.RevisionInput{ModelMount: &deployment.ModelMountInput{DefinitionPath: &path}})
	}
	for _, d := range []string{"", "models", "/models", "/" + text(deployment.MaxMountPathLength)} {
		add(`{"modelMountConfig":{"mountDestination":"`+d+`"}}`, func() error {
			_, err := deployment.ServeModel(errcode.Create, deployment.ModelSources{
				Definitions: []json.RawMessage{json.RawMessage(`{"models":[{"name":"m","service":{"port":80,"start_command":"a"}}]}`)},
				Destination: &d,
			})
			return err
		})
	}
	return out
}
