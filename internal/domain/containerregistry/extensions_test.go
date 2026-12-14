package containerregistry_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/domain/containerregistry"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func ptr(s string) *string { return &s }

func newRegistry(t *testing.T) *entityext.Registry[containerregistry.Spec] {
	t.Helper()
	r := entityext.NewRegistry[containerregistry.Spec](containerregistry.Kind)
	if err := containerregistry.Register(r); err != nil {
		t.Fatal(err)
	}
	return r
}

// paths lists the field paths in the FieldErrors of an error chain.
func paths(t *testing.T, err error) []string {
	t.Helper()
	var fe entityext.FieldErrors
	if !errors.As(err, &fe) {
		t.Fatalf("no field errors in %v", err)
	}
	out := make([]string, len(fe))
	for i, f := range fe {
		out[i] = f.Path
	}
	slices.Sort(out)
	return out
}

func TestEveryExtensionIsRegisteredAsBuiltIn(t *testing.T) {
	r := newRegistry(t)
	want := []string{"docker", "ecr", "ecr-public", "github", "gitlab", "harbor", "harbor2", "local", "ocp"}
	var got []string
	for _, d := range r.List(true) {
		got = append(got, string(d.Name))
		if d.Source != entityext.SourceBuiltin {
			t.Errorf("%s is not built in", d.Name)
		}
		if len(d.SecretFields) != 0 || len(d.SecretSchema) != 0 {
			t.Errorf("%s takes an entity extension secret: the login is the credential", d.Name)
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
}

func TestQueryKeysAreOwnerKindAndRegion(t *testing.T) {
	r := newRegistry(t)
	keys := map[string][]string{}
	for _, d := range r.List(true) {
		for _, k := range d.QueryKeys {
			if k.Type != entityext.KeyString {
				t.Errorf("%s key %s is %s", d.Name, k.Name, k.Type)
			}
			keys[string(d.Name)] = append(keys[string(d.Name)], k.Name)
		}
	}
	want := map[string][]string{"github": {"owner_kind"}, "ecr": {"region"}, "ecr-public": {"region"}}
	if len(keys) != len(want) {
		t.Fatalf("query keys = %v, want %v", keys, want)
	}
	for n, k := range want {
		if !slices.Equal(keys[n], k) {
			t.Errorf("%s keys = %v, want %v", n, keys[n], k)
		}
	}
	region := entityext.KeyValue{Key: "region", Value: entityext.StringValue("us-east-1")}
	name := entityext.Name("docker")
	if err := r.CheckQuery(&name, []entityext.KeyValue{region}); err == nil {
		t.Error("docker accepted the region key")
	}
	name = "ecr"
	if err := r.CheckQuery(&name, []entityext.KeyValue{region}); err != nil {
		t.Errorf("ecr rejected the region key: %v", err)
	}
	if got := r.Declaring([]entityext.KeyValue{region}); !slices.Equal(got, []entityext.Name{"ecr", "ecr-public"}) {
		t.Errorf("declaring region = %v", got)
	}
}

func TestEcrAndEcrPublicShareTheSettingsShape(t *testing.T) {
	r := newRegistry(t)
	a, _ := r.Get("ecr")
	b, _ := r.Get("ecr-public")
	if string(a.Settings.Schema()) != string(b.Settings.Schema()) {
		t.Error("the two names have different settings schemas")
	}
	if a.Spec.Match != containerregistry.MatchPrefix || b.Spec.Match != containerregistry.MatchExact {
		t.Errorf("match = %s and %s, want prefix and exact", a.Spec.Match, b.Spec.Match)
	}
}

func TestValidate(t *testing.T) {
	r := newRegistry(t)
	long := strings.Repeat("a", 256)
	cases := []struct {
		name     string
		in       containerregistry.Input
		wantPath []string // nil: accepted
	}{
		{"docker with a namespace and a basic login", in("docker", ptr("library"), `{}`, containerregistry.CredentialBasic), nil},
		{"docker anonymous", in("docker", ptr("library"), `{}`, ""), nil},
		{"docker without a namespace", in("docker", nil, `{}`, ""), []string{"namespace"}},
		{"docker with an empty namespace", in("docker", ptr(""), `{}`, ""), []string{"namespace"}},
		{"docker with a settings field", in("docker", ptr("library"), `{"region":"x"}`, ""), []string{"settings.region"}},
		{"docker with a token", in("docker", ptr("library"), `{}`, containerregistry.CredentialToken), []string{"credential_id"}},
		{"docker with a webhook secret", withWebhook(in("docker", ptr("library"), `{}`, "")), []string{"webhook_secret"}},
		{"docker without settings", in("docker", ptr("library"), ``, ""), nil},

		{"harbor namespace", in("harbor", ptr("my-project"), `{}`, containerregistry.CredentialBasic), nil},
		{"harbor with dots and underscores", in("harbor", ptr("a.b_c-d"), `{}`, ""), nil},
		{"harbor upper case", in("harbor", ptr("My-Project"), `{}`, ""), []string{"namespace"}},
		{"harbor leading dash", in("harbor", ptr("-a"), `{}`, ""), []string{"namespace"}},
		{"harbor double separator", in("harbor", ptr("a--b"), `{}`, ""), []string{"namespace"}},
		{"harbor 255 bytes", in("harbor", ptr(strings.Repeat("a", 255)), `{}`, ""), nil},
		{"harbor 256 bytes", in("harbor", ptr(long), `{}`, ""), []string{"namespace"}},
		{"harbor without a namespace", in("harbor", nil, `{}`, ""), []string{"namespace"}},
		{"harbor2 with a webhook secret", withWebhook(in("harbor2", ptr("proj"), `{}`, containerregistry.CredentialBasic)), nil},
		{"harbor2 pattern", in("harbor2", ptr("Proj"), `{}`, ""), []string{"namespace"}},
		{"harbor with a webhook secret", withWebhook(in("harbor", ptr("proj"), `{}`, "")), []string{"webhook_secret"}},

		{"github users", in("github", ptr("octo"), `{"owner_kind":"users"}`, containerregistry.CredentialToken), nil},
		{"github orgs", in("github", ptr("octo"), `{"owner_kind":"orgs"}`, ""), nil},
		{"github without owner_kind", in("github", ptr("octo"), `{}`, ""), []string{"settings.owner_kind"}},
		{"github unknown owner_kind", in("github", ptr("octo"), `{"owner_kind":"teams"}`, ""), []string{"settings.owner_kind"}},
		{"github the old key name", in("github", ptr("octo"), `{"entity_type":"users"}`, ""), []string{"settings.entity_type", "settings.owner_kind"}},
		{"github with a basic login", in("github", ptr("octo"), `{"owner_kind":"users"}`, containerregistry.CredentialBasic), []string{"credential_id"}},
		{"github without a namespace", in("github", nil, `{"owner_kind":"users"}`, ""), []string{"namespace"}},

		{"gitlab", in("gitlab", ptr("group/proj"), `{"api_endpoint":"https://gitlab.example.com"}`, containerregistry.CredentialToken), nil},
		{"gitlab without the endpoint", in("gitlab", ptr("group/proj"), `{}`, ""), []string{"settings.api_endpoint"}},
		{"gitlab endpoint is not http", in("gitlab", ptr("group/proj"), `{"api_endpoint":"ftp://x"}`, ""), []string{"settings.api_endpoint"}},
		{"gitlab endpoint has a blank", in("gitlab", ptr("group/proj"), `{"api_endpoint":"https://a b"}`, ""), []string{"settings.api_endpoint"}},

		{"ecr with a region", in("ecr", ptr("repo"), `{"region":"ap-northeast-2"}`, containerregistry.CredentialAWSKey), nil},
		{"ecr without a region", in("ecr", ptr("repo"), `{}`, ""), nil},
		{"ecr bad region", in("ecr", ptr("repo"), `{"region":"US East"}`, ""), []string{"settings.region"}},
		{"ecr with a basic login", in("ecr", ptr("repo"), `{}`, containerregistry.CredentialBasic), []string{"credential_id"}},
		{"ecr-public", in("ecr-public", ptr("alias"), `{"region":"us-east-1"}`, containerregistry.CredentialAWSKey), nil},
		{"ecr-public without a namespace", in("ecr-public", nil, `{}`, ""), []string{"namespace"}},

		{"local without a namespace", in("local", nil, `{}`, ""), nil},
		{"local with a namespace", in("local", ptr("x"), `{}`, ""), []string{"namespace"}},
		{"local with an empty namespace", in("local", ptr(""), `{}`, ""), []string{"namespace"}},
		{"local with a login", in("local", nil, `{}`, containerregistry.CredentialBasic), []string{"credential_id"}},

		{"ocp", in("ocp", ptr("proj"), `{}`, containerregistry.CredentialBasic), nil},
		{"ocp without a namespace", in("ocp", nil, `{}`, ""), []string{"namespace"}},

		{"url without a scheme", withURL(in("docker", ptr("a"), `{}`, ""), "registry.example.com:5000"), nil},
		{"url with a path", withURL(in("docker", ptr("a"), `{}`, ""), "https://r.example.com/base"), nil},
		{"empty url", withURL(in("docker", ptr("a"), `{}`, ""), ""), []string{"url"}},
		{"ftp url", withURL(in("docker", ptr("a"), `{}`, ""), "ftp://r.example.com"), []string{"url"}},
		{"url with a blank", withURL(in("docker", ptr("a"), `{}`, ""), "https://r .example.com"), []string{"url"}},
		{"url of 513 bytes", withURL(in("docker", ptr("a"), `{}`, ""), "https://"+strings.Repeat("a", 505)), []string{"url"}},
		{"several errors together", withURL(in("local", ptr("x"), `{}`, containerregistry.CredentialBasic), ""), []string{"credential_id", "namespace", "url"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := containerregistry.Validate(r, errcode.Create, c.in)
			if c.wantPath == nil {
				if err != nil {
					t.Fatalf("rejected: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("accepted")
			}
			var e *errcode.Error
			if !errors.As(err, &e) || e.Kind != errcode.InvalidInput {
				t.Errorf("error = %v, want InvalidInput", err)
			}
			if got := paths(t, err); !slices.Equal(got, c.wantPath) {
				t.Errorf("paths = %v, want %v (%v)", got, c.wantPath, err)
			}
		})
	}
}

func TestUnknownExtensionIsInvalidInput(t *testing.T) {
	r := newRegistry(t)
	_, err := containerregistry.Validate(r, errcode.Create, in("quay", ptr("x"), `{}`, ""))
	var e *errcode.Error
	if !errors.As(err, &e) || e.Kind != errcode.InvalidInput {
		t.Fatalf("err = %v", err)
	}
}

func TestSettingsAreReturnedForTheStore(t *testing.T) {
	r := newRegistry(t)
	s, err := containerregistry.Validate(r, errcode.Create, in("github", ptr("octo"), `{ "owner_kind": "orgs" }`, ""))
	if err != nil {
		t.Fatal(err)
	}
	got, err := entityext.DecodeSettings[containerregistry.GitHubSettings](s)
	if err != nil || got.OwnerKind != "orgs" {
		t.Fatalf("decoded %+v, %v", got, err)
	}
}

func TestErrorsNeverHoldTheInput(t *testing.T) {
	r := newRegistry(t)
	const marker = "SECRET-LOOKING-VALUE"
	_, err := containerregistry.Validate(r, errcode.Create, in("harbor", ptr(marker), `{}`, ""))
	if err == nil || strings.Contains(err.Error(), marker) {
		t.Fatalf("err = %v", err)
	}
	_, err = containerregistry.Validate(r, errcode.Create, in("github", ptr("a"), `{"owner_kind":"`+marker+`"}`, ""))
	if err == nil || strings.Contains(err.Error(), marker) {
		t.Fatalf("err = %v", err)
	}
}

func in(typ string, ns *string, settings string, cred containerregistry.CredentialType) containerregistry.Input {
	var raw json.RawMessage
	if settings != "" {
		raw = json.RawMessage(settings)
	}
	return containerregistry.Input{
		Type: entityext.Name(typ), URL: "https://registry.example.com", Namespace: ns,
		Settings: raw, Credential: cred,
	}
}

func withWebhook(i containerregistry.Input) containerregistry.Input {
	i.WebhookSecret = true
	return i
}

func withURL(i containerregistry.Input, u string) containerregistry.Input {
	i.URL = u
	return i
}
