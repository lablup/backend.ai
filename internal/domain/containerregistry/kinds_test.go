package containerregistry_test

import (
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func settings(t *testing.T, raw string) entityext.Settings {
	t.Helper()
	s, err := entityext.NewSettings([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCheckServerSettings(t *testing.T) {
	cases := []struct {
		name, typ, raw string
		ok             bool
	}{
		{"harbor2 empty", "harbor2", `{}`, true},
		{"harbor2 unknown key", "harbor2", `{"region":"x"}`, false},
		{"gitlab without api_endpoint", "gitlab", `{}`, false},
		{"gitlab with api_endpoint", "gitlab", `{"api_endpoint":"https://gitlab.com"}`, true},
		{"gitlab empty api_endpoint", "gitlab", `{"api_endpoint":""}`, false},
		{"gitlab unknown key", "gitlab", `{"api_endpoint":"x","region":"y"}`, false},
		{"ecr without region", "ecr", `{}`, true},
		{"ecr with region", "ecr", `{"region":"us-east-1"}`, true},
		{"ecr-public with region", "ecr-public", `{"region":"us-east-1"}`, false},
		{"region not a string", "ecr", `{"region":1}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := containerregistry.CheckServerSettings(errcode.Create, c.typ, settings(t, c.raw))
			if c.ok != (err == nil) {
				t.Fatalf("err = %v, want ok=%v", err, c.ok)
			}
			if err != nil {
				wantKind(t, err, errcode.InvalidInput)
			}
		})
	}
}

func TestCreateInputChecksSettings(t *testing.T) {
	in := validCreate()
	in.Type = "gitlab"
	wantKind(t, in.Validate(), errcode.InvalidInput)
	in.Settings = settings(t, `{"api_endpoint":"https://gitlab.com"}`)
	if err := in.Validate(); err != nil {
		t.Fatalf("Validate() = %v", err)
	}
}

func TestNamespaceRule(t *testing.T) {
	local := containerregistry.NamespaceRuleOf("local")
	if err := local.CheckNamespace(errcode.Create, ""); err != nil {
		t.Fatalf("local takes the empty namespace: %v", err)
	}
	wantKind(t, local.CheckNamespace(errcode.Create, "library"), errcode.InvalidInput)
	harbor := containerregistry.NamespaceRuleOf("harbor2")
	wantKind(t, harbor.CheckNamespace(errcode.Create, ""), errcode.InvalidInput)
	if err := harbor.CheckNamespace(errcode.Create, "library"); err != nil {
		t.Fatalf("harbor2 takes a namespace: %v", err)
	}
	if err := harbor.CheckSettings(errcode.Create, settings(t, `{}`)); err != nil {
		t.Fatalf("harbor2 takes empty settings: %v", err)
	}
	wantKind(t, harbor.CheckSettings(errcode.Create, settings(t, `{"owner_kind":"users"}`)), errcode.InvalidInput)
	gh := containerregistry.NamespaceRuleOf("github")
	wantKind(t, gh.CheckSettings(errcode.Create, settings(t, `{}`)), errcode.InvalidInput)
	wantKind(t, gh.CheckSettings(errcode.Create, settings(t, `{"owner_kind":"teams"}`)), errcode.InvalidInput)
	for _, k := range []string{"users", "orgs"} {
		if err := gh.CheckSettings(errcode.Create, settings(t, `{"owner_kind":"`+k+`"}`)); err != nil {
			t.Fatalf("owner_kind %s: %v", k, err)
		}
	}
}
