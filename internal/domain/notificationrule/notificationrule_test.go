package notificationrule_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/notificationrule"
)

func TestTypesHaveAnObjectSchema(t *testing.T) {
	types := notificationrule.Types()
	if len(types) != 4 {
		t.Fatalf("%d rule types, want 4", len(types))
	}
	for _, ty := range types {
		var doc struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(ty.DataSchema, &doc); err != nil {
			t.Fatalf("%s: %v", ty.Name, err)
		}
		if doc.Type != "object" || len(doc.Properties) == 0 || len(doc.Required) != len(doc.Properties) {
			t.Errorf("%s: schema = %s", ty.Name, ty.DataSchema)
		}
	}
}

func TestCheckTemplate(t *testing.T) {
	cases := []struct {
		name     string
		ruleType string
		template string
		ok       bool
	}{
		{"session variables", "session.started", "{{.Data.session_name}} is {{.Data.status}} ({{.RuleType}})", true},
		{"empty template", "session.terminated", "", true},
		{"deployment variables", "deployment.state.changed", "{{.Data.deployment_name}}: {{.Data.from_status}} to {{.Data.to_status}}", true},
		{"unknown variable", "session.started", "{{.Data.nope}}", false},
		{"syntax error", "session.started", "{{.Data.session_name", false},
		{"unknown rule type", "session.unknown", "x", false},
		{"deployment key in a session rule", "session.started", "{{.Data.deployment_id}}", false},
	}
	for _, c := range cases {
		err := notificationrule.CheckTemplate(errcode.Create, c.ruleType, c.template)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok = %v", c.name, err, c.ok)
		}
		if err != nil && !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s: err = %v, want InvalidInput", c.name, err)
		}
	}
}

func TestCreateInputValidate(t *testing.T) {
	in := notificationrule.CreateInput{Name: "n", RuleType: "session.started", MessageTemplate: "{{.Data.session_id}}"}
	if err := in.Validate(); err != nil {
		t.Fatal(err)
	}
	in.MessageTemplate = strings.Repeat("a", notificationrule.MaxTemplateLength+1)
	if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("long template = %v", err)
	}
	in.MessageTemplate, in.RuleType = "x", "nope"
	if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("unknown rule type = %v", err)
	}
}

func TestUpdateInput(t *testing.T) {
	var in notificationrule.UpdateInput
	if !in.IsEmpty() {
		t.Fatal("zero input is not empty")
	}
	empty := ""
	in.Name = &empty
	if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("empty name = %v", err)
	}
}
