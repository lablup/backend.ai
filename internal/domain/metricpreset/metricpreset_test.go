package metricpreset_test

import (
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
		"all three":      {`sum(rate(m{${{labels}}}[${{window}}])) by (${{group_by}})`, true},
		"inner space":    {`m{${{ labels }}}`, true},
		"no placeholder": {`up`, true},
		"plain selector": {`m{job="x"}`, true},
		"unknown name":   {`m{${{filters}}}`, false},
		"sentence":       {`m{${{ the labels }}}`, false},
		"comment":        {`m{${{labels # all}}}`, false},
		"old labels":     {`m{{labels}}`, false},
		"old window":     {`rate(m[{window}])`, false},
		"old group":      {`sum(m) by ({group_by})`, false},
		"triple brace":   {`m{{{labels}}}`, false},
		"unclosed":       {`m{${{labels}`, false},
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
	valid := metricpreset.CreateInput{Name: "cpu", MetricName: "cpu_util", QueryTemplate: "m{${{labels}}}"}
	if err := valid.Validate(); err != nil {
		t.Fatalf("a valid input was refused: %v", err)
	}
	neg, huge, window, agent, bad := -1, math.MaxInt32+1, "5m", metricpreset.TargetAgent, metricpreset.TargetType("node")
	badWindow := "5 minutes"
	cases := map[string]func(in *metricpreset.CreateInput){
		"blank name":     func(in *metricpreset.CreateInput) { in.Name = "  " },
		"long name":      func(in *metricpreset.CreateInput) { in.Name = strings.Repeat("a", 257) },
		"no metric name": func(in *metricpreset.CreateInput) { in.MetricName = "" },
		"negative rank":  func(in *metricpreset.CreateInput) { in.Rank = &neg },
		"huge rank":      func(in *metricpreset.CreateInput) { in.Rank = &huge },
		"block template": func(in *metricpreset.CreateInput) { in.QueryTemplate = "{% if x %}m{${{labels}}}{% endif %}" },
		"comment":        func(in *metricpreset.CreateInput) { in.QueryTemplate = "{# note #}m{${{labels}}}" },
		"agent label": func(in *metricpreset.CreateInput) {
			in.TargetType, in.FilterLabels = &agent, []string{"backendai_session_id"}
		},
		"agent group label": func(in *metricpreset.CreateInput) {
			in.TargetType, in.GroupLabels = &agent, []string{"backendai_agent_id", "backendai_kernel_id"}
		},
		"target type":  func(in *metricpreset.CreateInput) { in.TargetType = &bad },
		"time window":  func(in *metricpreset.CreateInput) { in.TimeWindow = &badWindow },
		"old template": func(in *metricpreset.CreateInput) { in.QueryTemplate = "m{{labels}}" },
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
	if err := (metricpreset.UpdateInput{QueryTemplate: patch.Set("m{{labels}}")}).Validate(); err == nil {
		t.Fatal("an old template was accepted")
	}
}
