package containerregistry_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestEachExtensionSettingsGiveAJSONSchema(t *testing.T) {
	r := newRegistry(t)
	wantProps := map[string][]string{
		"docker": nil, "harbor": nil, "harbor2": nil, "local": nil, "ocp": nil,
		"github": {"owner_kind"}, "gitlab": {"api_endpoint"}, "ecr": {"region"}, "ecr-public": {"region"},
	}
	for _, d := range r.List(true) {
		var doc struct {
			Type       string                    `json:"type"`
			Properties map[string]map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(d.SettingsSchema, &doc); err != nil {
			t.Errorf("%s: the schema is not JSON: %v", d.Name, err)
			continue
		}
		if doc.Type != "object" {
			t.Errorf("%s: schema type = %q, want object", d.Name, doc.Type)
		}
		var got []string
		for k := range doc.Properties {
			got = append(got, k)
		}
		slices.Sort(got)
		if !slices.Equal(got, wantProps[string(d.Name)]) {
			t.Errorf("%s: schema properties = %v, want %v", d.Name, got, wantProps[string(d.Name)])
		}
	}
}

func TestSettingsOfAWrongTypeAreInvalidInputWithThePath(t *testing.T) {
	r := newRegistry(t)
	for name, input := range map[string]containerregistry.Input{
		"github owner_kind is a number":  in("github", ptr("octo"), `{"owner_kind":5}`, ""),
		"gitlab api_endpoint is a bool":  in("gitlab", ptr("g/p"), `{"api_endpoint":true}`, ""),
		"ecr region is an array":         in("ecr", ptr("repo"), `{"region":["x"]}`, ""),
		"docker takes no settings field": in("docker", ptr("lib"), `{"anything":1}`, ""),
	} {
		_, err := containerregistry.Validate(r, errcode.Create, input)
		var e *errcode.Error
		if !errors.As(err, &e) || e.Kind != errcode.InvalidInput {
			t.Errorf("%s: err = %v, want InvalidInput", name, err)
			continue
		}
		if got := paths(t, err); len(got) != 1 || !strings.HasPrefix(got[0], "settings.") {
			t.Errorf("%s: paths = %v, want one path under settings", name, got)
		}
	}
}

func TestGitHubOwnerKindEnumIsInTheSchema(t *testing.T) {
	r := newRegistry(t)
	e, ok := r.Get(containerregistry.NameGitHub)
	if !ok {
		t.Fatal("github is not registered")
	}
	var doc struct {
		Properties map[string]struct {
			Enum []string `json:"enum"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(e.Settings.Schema(), &doc); err != nil {
		t.Fatal(err)
	}
	if got := doc.Properties["owner_kind"].Enum; !slices.Equal(got, []string{"users", "orgs"}) {
		t.Errorf("owner_kind enum = %v, want users and orgs", got)
	}
}
