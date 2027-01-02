package metricpreset_test

import (
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/metricpreset"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func TestCheckTemplate(t *testing.T) {
	cases := map[string]struct {
		template string
		ok       bool
	}{
		"plain":          {`up`, true},
		"selector":       {`sum(rate(m{job="x"}[5m])) by (y)`, true},
		"old labels":     {`m{${{labels}}}`, false},
		"old window":     {`rate(m[${{window}}])`, false},
		"old group":      {`sum by (${{group_by}})(m)`, false},
		"other variable": {`m{${{filters}}}`, false},
		"unclosed":       {`m{${{`, false},
		"empty":          {`  `, false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			err := metricpreset.CheckTemplate(errcode.Create, c.template)
			if (err == nil) != c.ok {
				t.Fatalf("err = %v, want ok = %v", err, c.ok)
			}
		})
	}
}

func TestCreateInput(t *testing.T) {
	valid := metricpreset.CreateInput{Name: "cpu", MetricName: "cpu_util", QueryTemplate: "m"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("a valid input was refused: %v", err)
	}
	neg, huge, window, agent, bad := -1, math.MaxInt32+1, "5m", metricpreset.TargetAgent, metricpreset.TargetType("node")
	badWindow := "5 minutes"
	cases := map[string]func(in *metricpreset.CreateInput){
		"blank name":      func(in *metricpreset.CreateInput) { in.Name = "  " },
		"long name":       func(in *metricpreset.CreateInput) { in.Name = strings.Repeat("a", 257) },
		"no metric name":  func(in *metricpreset.CreateInput) { in.MetricName = "" },
		"negative rank":   func(in *metricpreset.CreateInput) { in.Rank = &neg },
		"huge rank":       func(in *metricpreset.CreateInput) { in.Rank = &huge },
		"labels variable": func(in *metricpreset.CreateInput) { in.QueryTemplate = "m{${{labels}}}" },
		"window variable": func(in *metricpreset.CreateInput) { in.QueryTemplate = "m[${{window}}]" },
		"agent label": func(in *metricpreset.CreateInput) {
			in.TargetType, in.FilterLabels = &agent, []string{"backendai_session_id"}
		},
		"agent group label": func(in *metricpreset.CreateInput) {
			in.TargetType, in.GroupLabels = &agent, []string{"backendai_agent_id", "backendai_kernel_id"}
		},
		"target type": func(in *metricpreset.CreateInput) { in.TargetType = &bad },
		"time window": func(in *metricpreset.CreateInput) { in.TimeWindow = &badWindow },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			in := valid
			mutate(&in)
			if err := in.Validate(); err == nil {
				t.Fatal("an invalid input was accepted")
			}
		})
	}
	ok := valid
	ok.TimeWindow, ok.TargetType = &window, &agent
	ok.FilterLabels, ok.GroupLabels = []string{"backendai_agent_id", "backendai_resource_group_id"}, []string{"backendai_agent_id"}
	if err := ok.Validate(); err != nil {
		t.Fatalf("a time window and a target type were refused: %v", err)
	}
}

func TestUpdateInput(t *testing.T) {
	if !(metricpreset.UpdateInput{}).IsEmpty() {
		t.Fatal("an empty input is not empty")
	}
	clear := metricpreset.UpdateInput{Description: patch.Null[string](), TimeWindow: patch.Null[string]()}
	if err := clear.Validate(); err != nil || clear.IsEmpty() {
		t.Fatalf("clearing the description and the time window: err = %v", err)
	}
	if err := (metricpreset.UpdateInput{Name: patch.Null[string]()}).Validate(); err == nil {
		t.Fatal("a null name was accepted")
	}
	if err := (metricpreset.UpdateInput{TargetType: patch.Null[metricpreset.TargetType]()}).Validate(); err == nil {
		t.Fatal("a null target type was accepted")
	}
	if err := (metricpreset.UpdateInput{QueryTemplate: patch.Set("m{${{labels}}}")}).Validate(); err == nil {
		t.Fatal("an old template was accepted")
	}
}

func TestAnAgentPresetTakesNoWorkloadLabel(t *testing.T) {
	agent := metricpreset.TargetAgent
	for _, label := range []string{
		"backendai_workload_id", "backendai_runtime_id", "backendai_replica_group_id", "backendai_revision_id",
		"backendai_sessionless_deployment_id",
	} {
		if err := metricpreset.CheckLabels(errcode.Create, &agent, nil, []string{label}); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: got %v, want InvalidInput", label, err)
		}
	}
}
