package containerregistry

import (
	"encoding/json"
	"slices"
	"testing"
)

// schemaKeys returns the property names and the required names of a JSON Schema object.
func schemaKeys(t *testing.T, raw json.RawMessage) (props, required []string) {
	t.Helper()
	var doc struct {
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for name := range doc.Properties {
		props = append(props, name)
	}
	slices.Sort(props)
	slices.Sort(doc.Required)
	return props, doc.Required
}

func sorted(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}

// The settings schema of each type and the rule that checks its settings name the same keys.
func TestSettingsSchemasMatchTheRules(t *testing.T) {
	table, err := typeTable()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range table {
		serverProps, serverRequired := schemaKeys(t, row.server.Schema())
		rule := serverRule(row.name)
		if !slices.Equal(serverProps, sorted(rule.allowed)) || !slices.Equal(serverRequired, sorted(rule.required)) {
			t.Errorf("%s server: schema keys %v required %v, rule keys %v required %v", row.name, serverProps, serverRequired, rule.allowed, rule.required)
		}
		nsProps, nsRequired := schemaKeys(t, row.ns.Schema())
		ns := NamespaceRuleOf(row.name).keys
		if !slices.Equal(nsProps, sorted(ns.allowed)) || !slices.Equal(nsRequired, sorted(ns.required)) {
			t.Errorf("%s namespace: schema keys %v required %v, rule keys %v required %v", row.name, nsProps, nsRequired, ns.allowed, ns.required)
		}
	}
}

// The credential kinds of each type are the kinds the credential domain declares, and the
// query keys of each type are keys of its settings.
func TestTypeTableIsConsistent(t *testing.T) {
	table, err := typeTable()
	if err != nil {
		t.Fatal(err)
	}
	known := []string{CredentialBasic, CredentialToken, CredentialAWSKey, CredentialKeypair}
	for _, row := range table {
		for _, k := range row.credentialTypes {
			if !slices.Contains(known, k) {
				t.Errorf("%s takes the credential kind %q, which is not a kind", row.name, k)
			}
		}
	}
	if _, err := NewQueryRegistry(); err != nil {
		t.Fatal(err)
	}
}
