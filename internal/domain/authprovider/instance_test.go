package authprovider_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/authprovider"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

func validCreate() authprovider.CreateInput {
	return authprovider.CreateInput{
		Slug: "corp-sso", Kind: "oidc", Name: "Corporate SSO", Settings: json.RawMessage(`{}`),
	}.WithDefaults()
}

func kindOf(err error) errcode.Kind {
	k, _ := errcode.KindOf(err)
	return k
}

func TestCreateInputDefaults(t *testing.T) {
	in := validCreate()
	if in.Provisioning != authprovider.ProvisioningDeny || in.RoleCap != authprovider.RoleUser {
		t.Errorf("defaults = %q, %q, want deny and user", in.Provisioning, in.RoleCap)
	}
	if err := in.Validate(); err != nil {
		t.Errorf("a valid input is refused: %v", err)
	}
}

func TestCreateInputRefusals(t *testing.T) {
	admin := authprovider.RoleAdmin
	user := authprovider.RoleUser
	domain := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	policy := entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7()))
	project := entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	cases := []struct {
		name string
		edit func(*authprovider.CreateInput)
		want errcode.Kind
	}{
		{"role cap user with create role admin", func(in *authprovider.CreateInput) { in.CreateRole = &admin }, errcode.InvalidInput},
		{"create without a role", func(in *authprovider.CreateInput) { in.Provisioning = authprovider.ProvisioningCreate }, errcode.InvalidInput},
		{"create without a domain", func(in *authprovider.CreateInput) {
			in.Provisioning, in.CreateRole, in.CreateResourcePolicyID = authprovider.ProvisioningCreate, &user, &policy
		}, errcode.InvalidInput},
		{"create without a policy", func(in *authprovider.CreateInput) {
			in.Provisioning, in.CreateRole, in.CreateDomainID = authprovider.ProvisioningCreate, &user, &domain
		}, errcode.InvalidInput},
		{"the reserved slug", func(in *authprovider.CreateInput) { in.Slug = "password" }, errcode.Conflict},
		{"the kind password", func(in *authprovider.CreateInput) { in.Kind = "password" }, errcode.Conflict},
		{"a slug that starts with a digit", func(in *authprovider.CreateInput) { in.Slug = "1sso" }, errcode.InvalidInput},
		{"a slug with upper case", func(in *authprovider.CreateInput) { in.Slug = "Corp" }, errcode.InvalidInput},
		{"an unknown provisioning", func(in *authprovider.CreateInput) { in.Provisioning = "auto" }, errcode.InvalidInput},
		{"no settings", func(in *authprovider.CreateInput) { in.Settings = nil }, errcode.InvalidInput},
		{"an email domain with an at sign", func(in *authprovider.CreateInput) { in.EmailDomains = []string{"a@example.com"} }, errcode.InvalidInput},
		{"a repeated group project", func(in *authprovider.CreateInput) {
			p := authprovider.GroupProject{Group: "dev", ProjectID: project}
			in.GroupProjects = []authprovider.GroupProject{p, p}
		}, errcode.InvalidInput},
		{"an empty group", func(in *authprovider.CreateInput) {
			in.GroupProjects = []authprovider.GroupProject{{Group: "", ProjectID: project}}
		}, errcode.InvalidInput},
	}
	for _, c := range cases {
		in := validCreate()
		c.edit(&in)
		if got := kindOf(in.Validate()); got != c.want {
			t.Errorf("%s: kind = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCreateInputTakesAdminRoleUnderAdminCap(t *testing.T) {
	admin := authprovider.RoleAdmin
	in := validCreate()
	in.RoleCap, in.CreateRole = authprovider.RoleAdmin, &admin
	if err := in.Validate(); err != nil {
		t.Errorf("an admin role under the admin cap is refused: %v", err)
	}
}

func TestNormalizeEmailDomains(t *testing.T) {
	got, err := authprovider.NormalizeEmailDomains(errcode.Create, []string{" Example.COM ", "corp.example"})
	if err != nil || strings.Join(got, ",") != "example.com,corp.example" {
		t.Errorf("NormalizeEmailDomains() = %v, %v", got, err)
	}
	if _, err := authprovider.NormalizeEmailDomains(errcode.Create, []string{""}); err == nil {
		t.Error("an empty domain is accepted")
	}
}

func TestUpdateInput(t *testing.T) {
	var in authprovider.UpdateInput
	if !in.IsEmpty() || in.ChangesTemplate() {
		t.Error("the zero input changes something")
	}
	for name, edit := range map[string]func(*authprovider.UpdateInput){
		"name":           func(in *authprovider.UpdateInput) { n := "x"; in.Name = &n },
		"group claim":    func(in *authprovider.UpdateInput) { in.GroupClaim = patch.Null[string]() },
		"group projects": func(in *authprovider.UpdateInput) { in.GroupProjects = &[]authprovider.GroupProject{} },
		"secret":         func(in *authprovider.UpdateInput) { in.Secret = json.RawMessage(`{}`) },
	} {
		in := authprovider.UpdateInput{}
		edit(&in)
		if in.IsEmpty() {
			t.Errorf("%s: the input is empty", name)
		}
		if in.ChangesTemplate() {
			t.Errorf("%s: the input changes the template", name)
		}
	}
	role := authprovider.RoleAdmin
	if (authprovider.UpdateInput{RoleCap: &role}).ChangesTemplate() != true {
		t.Error("a new role cap does not change the template")
	}
	if (authprovider.UpdateInput{CreateRole: patch.Null[string]()}).ChangesTemplate() != true {
		t.Error("a null create role does not change the template")
	}
	empty := ""
	if err := (authprovider.UpdateInput{Name: &empty}).Validate(); kindOf(err) != errcode.InvalidInput {
		t.Errorf("an empty name = %v, want InvalidInput", err)
	}
}

func TestCheckTemplateIDs(t *testing.T) {
	if err := authprovider.CheckTemplateIDs(errcode.Update, authprovider.Template{Provisioning: authprovider.ProvisioningCreate, CreateRole: "user", RoleCap: "user", HasDomain: true, HasPolicy: true}); err != nil {
		t.Errorf("a complete template is refused: %v", err)
	}
	if err := authprovider.CheckTemplateIDs(errcode.Update, authprovider.Template{Provisioning: authprovider.ProvisioningDeny, RoleCap: "user"}); err != nil {
		t.Errorf("deny needs no template: %v", err)
	}
	if err := authprovider.CheckTemplateIDs(errcode.Update, authprovider.Template{Provisioning: authprovider.ProvisioningCreate, CreateRole: "user", RoleCap: "user", HasPolicy: true}); err == nil {
		t.Error("create without a domain is accepted")
	}
}

func TestValidateBulkIDs(t *testing.T) {
	id := entity.NewID[entity.AuthProviderKind](uuid.Must(uuid.NewV7()))
	if err := authprovider.ValidateBulkIDs(errcode.Purge, nil); err == nil {
		t.Error("no id is accepted")
	}
	if err := authprovider.ValidateBulkIDs(errcode.Purge, []entity.AuthProviderID{id, id}); err == nil {
		t.Error("a repeated id is accepted")
	}
	if err := authprovider.ValidateBulkIDs(errcode.Purge, []entity.AuthProviderID{id}); err != nil {
		t.Errorf("one id is refused: %v", err)
	}
}

func TestMergeSecret(t *testing.T) {
	got, err := authprovider.MergeSecret(errcode.Update, json.RawMessage(`{"a":"1","b":"2"}`), json.RawMessage(`{"a":"3","b":null,"c":"4"}`))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(got, &m); err != nil || len(m) != 2 || m["a"] != "3" || m["c"] != "4" {
		t.Errorf("MergeSecret() = %s, %v", got, err)
	}
	if none, err := authprovider.MergeSecret(errcode.Update, json.RawMessage(`{"a":"1"}`), json.RawMessage(`{"a":null}`)); err != nil || none != nil {
		t.Errorf("removing the last key = %s, %v, want nil", none, err)
	}
	if _, err := authprovider.MergeSecret(errcode.Update, nil, json.RawMessage(`[]`)); kindOf(err) != errcode.InvalidInput {
		t.Errorf("a secret that is no object = %v, want InvalidInput", err)
	}
	fields, err := authprovider.SecretFields(json.RawMessage(`{"b":"x","a":null,"c":"y"}`))
	if err != nil || strings.Join(fields, ",") != "b,c" {
		t.Errorf("SecretFields() = %v, %v", fields, err)
	}
}

func TestAddressesOf(t *testing.T) {
	const base = "https://api.example/api"
	tests := []struct {
		name                  string
		base, slug            string
		redirect, backchannel bool
		want                  authprovider.Addresses
	}{
		{"redirect with a back-channel logout", base, "corp", true, true, authprovider.Addresses{
			Callback: base + "/v2/auth/redirect/corp/callback", BackchannelLogout: base + "/v2/auth/redirect/corp/backchannel-logout"}},
		{"redirect without a back-channel logout", base, "corp", true, false, authprovider.Addresses{Callback: base + "/v2/auth/redirect/corp/callback"}},
		{"a slug is escaped", base, "a b", true, false, authprovider.Addresses{Callback: base + "/v2/auth/redirect/a%20b/callback"}},
		{"not a redirect", base, "corp", false, true, authprovider.Addresses{}},
		{"no base", "", "corp", true, true, authprovider.Addresses{}},
	}
	for _, tt := range tests {
		if got := authprovider.AddressesOf(tt.base, tt.slug, tt.redirect, tt.backchannel); got != tt.want {
			t.Errorf("%s: %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestCheckPairNeedsTheBindPasswordWithTheBindDN(t *testing.T) {
	settings := func(raw string) entityext.Settings {
		s, err := entityext.NewSettings(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	withDN := settings(`{"url":"ldaps://dir","base_dn":"dc=x","bind_dn":"cn=svc"}`)
	anonymous := settings(`{"url":"ldaps://dir","base_dn":"dc=x"}`)
	for name, c := range map[string]struct {
		kind     entityext.Name
		settings entityext.Settings
		secret   json.RawMessage
		invalid  bool
	}{
		"a bind dn with no secret":         {"ldap", withDN, nil, true},
		"a bind dn with an empty password": {"ldap", withDN, json.RawMessage(`{"bind_password":""}`), true},
		"a password with no bind dn":       {"ldap", anonymous, json.RawMessage(`{"bind_password":"p"}`), true},
		"a bind dn with its password":      {"ldap", withDN, json.RawMessage(`{"bind_password":"p"}`), false},
		"an anonymous search":              {"ldap", anonymous, nil, false},
		"another kind needs no pair":       {"webhook", withDN, nil, false},
	} {
		err := authprovider.CheckPair(errcode.Create, c.kind, c.settings, c.secret)
		if c.invalid != (err != nil) || (err != nil && kindOf(err) != errcode.InvalidInput) {
			t.Errorf("%s: CheckPair = %v, want invalid = %v", name, err, c.invalid)
		}
	}
}
