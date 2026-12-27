package resolver_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/deployment"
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
	for _, tc := range append(sessionRecipeCases(), deploymentRecipeCases()...) {
		_, got := recipe.Parse(tc.kind, []byte(tc.raw))
		want := tc.create()
		if (got == nil) != (want == nil) {
			t.Errorf("%.200s: recipe = %v, create = %v", tc.raw, got, want)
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
