package useridentity_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/useridentity"
)

func project() entity.ProjectID { return entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7())) }

func template() useridentity.Template {
	d := entity.NewID[entity.DomainKind](uuid.Must(uuid.NewV7()))
	rp := entity.NewID[entity.ResourcePolicyKind](uuid.Must(uuid.NewV7()))
	return useridentity.Template{DomainID: &d, Role: useridentity.RoleUser, ResourcePolicyID: &rp}
}

func creator() useridentity.Provider {
	return useridentity.Provider{Provisioning: useridentity.Create, RoleCap: useridentity.RoleUser, Template: template()}
}

func identity(username, email string) useridentity.Identity {
	return useridentity.Identity{Issuer: "https://idp.example", Subject: "sub-1", Profile: useridentity.Profile{Username: username, Email: email}}
}

func TestARoleIsAtMostItsCap(t *testing.T) {
	for _, c := range []struct {
		role, limit useridentity.Role
		want        bool
	}{
		{useridentity.RoleUser, useridentity.RoleUser, true},
		{useridentity.RoleUser, useridentity.RoleAdmin, true},
		{useridentity.RoleAdmin, useridentity.RoleAdmin, true},
		{useridentity.RoleAdmin, useridentity.RoleUser, false},
		{"superadmin", useridentity.RoleAdmin, false},
		{"monitor", useridentity.RoleAdmin, false},
		{useridentity.RoleUser, "superadmin", false},
	} {
		if got := c.role.AtMost(c.limit); got != c.want {
			t.Errorf("%q.AtMost(%q) = %v, want %v", c.role, c.limit, got, c.want)
		}
	}
}

func TestAnIdentityNeedsAnIssuerAndASubject(t *testing.T) {
	if err := identity("a", "a@x.org").Validate(); err != nil {
		t.Fatalf("Validate = %v, want none", err)
	}
	for name, i := range map[string]useridentity.Identity{
		"no issuer":    {Subject: "s"},
		"no subject":   {Issuer: "i"},
		"long subject": {Issuer: "i", Subject: strings.Repeat("s", useridentity.MaxSubjectLength+1)},
	} {
		if err := i.Validate(); !errors.Is(err, useridentity.ErrInvalidIdentity) {
			t.Errorf("%s: Validate = %v, want ErrInvalidIdentity", name, err)
		}
	}
}

func TestGroupsReadAStringOrAListOfStrings(t *testing.T) {
	claims := func(raw string) useridentity.Identity {
		return useridentity.Identity{Claims: map[string]json.RawMessage{"groups": json.RawMessage(raw)}}
	}
	for name, c := range map[string]struct {
		id   useridentity.Identity
		want []string
	}{
		"list":          {claims(`["a","b","a",""]`), []string{"a", "b"}},
		"string":        {claims(`"a"`), []string{"a"}},
		"object":        {claims(`{"a":1}`), nil},
		"number":        {claims(`3`), nil},
		"mixed list":    {claims(`["a",1]`), nil},
		"null":          {claims(`null`), nil},
		"missing claim": {useridentity.Identity{}, nil},
	} {
		if got := c.id.Groups("groups"); !slices.Equal(got, c.want) {
			t.Errorf("%s: Groups = %v, want %v", name, got, c.want)
		}
	}
	if got := claims(`["a"]`).Groups(""); got != nil {
		t.Errorf("Groups of no claim name = %v, want none", got)
	}
}

func TestAnEmailIsTrustedOnlyWhenEveryConditionHolds(t *testing.T) {
	trusting := useridentity.Provider{TrustEmail: true, EmailDomains: []string{"Corp.Example"}}
	verified := func(email string, v bool) useridentity.Identity {
		return useridentity.Identity{Profile: useridentity.Profile{Email: email, EmailVerified: v}}
	}
	for name, c := range map[string]struct {
		p    useridentity.Provider
		id   useridentity.Identity
		want bool
	}{
		"all hold":            {trusting, verified("a@corp.example", true), true},
		"unverified":          {trusting, verified("a@corp.example", false), false},
		"another domain":      {trusting, verified("a@other.example", true), false},
		"a subdomain":         {trusting, verified("a@sub.corp.example", true), false},
		"setting off":         {useridentity.Provider{EmailDomains: []string{"corp.example"}}, verified("a@corp.example", true), false},
		"empty list":          {useridentity.Provider{TrustEmail: true}, verified("a@corp.example", true), false},
		"no email":            {trusting, verified("", true), false},
		"no local part":       {trusting, verified("@corp.example", true), false},
		"nothing after the @": {trusting, verified("a@", true), false},
	} {
		if got := c.p.TrustsEmail(c.id); got != c.want {
			t.Errorf("%s: TrustsEmail = %v, want %v", name, got, c.want)
		}
	}
}

func TestALinkExcludesASuperadminAndAUserThatHasAnIdentity(t *testing.T) {
	ok := useridentity.Account{Active: true, Ready: true}
	if err := ok.CheckLinkable(); err != nil {
		t.Fatalf("CheckLinkable = %v, want none", err)
	}
	for name, a := range map[string]useridentity.Account{
		"superadmin":   {Superadmin: true, Active: true, Ready: true},
		"has identity": {HasIdentity: true, Active: true, Ready: true},
		"not ready":    {Active: true},
	} {
		if err := a.CheckLinkable(); !errors.Is(err, useridentity.ErrDenied) {
			t.Errorf("%s: CheckLinkable = %v, want ErrDenied", name, err)
		}
	}
	if err := (useridentity.Account{Ready: true}).CheckLinkable(); !errors.Is(err, useridentity.ErrInactive) {
		t.Errorf("an inactive user: CheckLinkable = %v, want ErrInactive", err)
	}
}

func TestALoginNeedsAReadyActiveUser(t *testing.T) {
	if err := (useridentity.Account{Active: true, Ready: true}).CheckLogin(); err != nil {
		t.Fatalf("CheckLogin = %v, want none", err)
	}
	if err := (useridentity.Account{Ready: true}).CheckLogin(); !errors.Is(err, useridentity.ErrInactive) {
		t.Errorf("an inactive user: CheckLogin = %v, want ErrInactive", err)
	}
	if err := (useridentity.Account{Active: true}).CheckLogin(); !errors.Is(err, useridentity.ErrDenied) {
		t.Errorf("a user that is not ready: CheckLogin = %v, want ErrDenied", err)
	}
}

func TestAnInactiveLoginCarriesTheUserAndTellsApprovalFromDeactivation(t *testing.T) {
	id := entity.NewID[entity.UserKind](uuid.Must(uuid.NewV7()))
	for name, tc := range map[string]struct {
		acc  useridentity.Account
		want error
	}{
		"awaits approval": {useridentity.Account{ID: id, Ready: true, AwaitsApproval: true}, useridentity.ErrApprovalPending},
		"deactivated":     {useridentity.Account{ID: id, Ready: true}, useridentity.ErrInactive},
	} {
		err := tc.acc.CheckLogin()
		if !errors.Is(err, tc.want) {
			t.Fatalf("%s: CheckLogin = %v, want %v", name, err, tc.want)
		}
		var ue *useridentity.UserError
		if !errors.As(err, &ue) || ue.UserID != id {
			t.Errorf("%s: the error does not carry the user: %v", name, err)
		}
	}
	active := useridentity.Account{ID: id, Ready: true, Active: true, AwaitsApproval: true}
	if err := active.CheckLogin(); err != nil {
		t.Errorf("an active user: CheckLogin = %v, want none", err)
	}
}

func TestAFullNameOverTheColumnIsCut(t *testing.T) {
	i := identity("alice", "alice@corp.example")
	i.Profile.FullName = strings.Repeat("가", 100)
	got, err := creator().NewUser(i)
	if err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(got.FullName)); n != 64 {
		t.Errorf("full name has %d characters, want 64", n)
	}
}

func TestACreatedUserTakesTheTemplateRoleAndTheNameOfTheAccount(t *testing.T) {
	got, err := creator().NewUser(identity("alice", "alice@corp.example"))
	if err != nil {
		t.Fatal(err)
	}
	want := useridentity.NewUser{Username: "alice", Email: "alice@corp.example", Role: useridentity.RoleUser, Active: true, EmailVerified: true}
	if got != want {
		t.Fatalf("NewUser = %+v, want %+v", got, want)
	}
}

// The email of an IdP that does not verify it (ldap and webhook by default) still lets the created
// user log in, and does not make the IdP trusted for linking.
func TestACreatedUserMayLogInWhenTheIdPDoesNotVerifyTheEmail(t *testing.T) {
	i := identity("alice", "alice@corp.example")
	i.Profile.EmailVerified = false
	got, err := creator().NewUser(i)
	if err != nil || !got.EmailVerified {
		t.Fatalf("NewUser = %+v, %v; want a verified email", got, err)
	}
	p := creator()
	p.TrustEmail = true
	if p.TrustsEmail(i) {
		t.Error("an unverified email of the IdP is trusted for linking")
	}
}

func TestTheUsernameFallsBackToTheEmailLocalPart(t *testing.T) {
	got, err := creator().NewUser(identity("", "bob@corp.example"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Username != "bob" {
		t.Fatalf("Username = %q, want bob", got.Username)
	}
}

func TestACreatedUserIsInactiveWhenTheInstanceRequiresApproval(t *testing.T) {
	p := creator()
	p.RequireApproval = true
	got, err := p.NewUser(identity("alice", "alice@corp.example"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Active {
		t.Fatal("the user is active, want inactive until approved")
	}
}

func TestACreationThatCannotHappenIsDenied(t *testing.T) {
	admin := creator()
	admin.Template.Role = useridentity.RoleAdmin
	superadmin := creator()
	superadmin.Template.Role = "superadmin"
	monitor := creator()
	monitor.Template.Role = "monitor"
	noDomain := creator()
	noDomain.Template.DomainID = nil
	noPolicy := creator()
	noPolicy.Template.ResourcePolicyID = nil
	deny := creator()
	deny.Provisioning = useridentity.Deny
	for name, c := range map[string]struct {
		p  useridentity.Provider
		id useridentity.Identity
	}{
		"template role above the cap": {admin, identity("a", "a@x.org")},
		"template role superadmin":    {superadmin, identity("a", "a@x.org")},
		"template role monitor":       {monitor, identity("a", "a@x.org")},
		"no template domain":          {noDomain, identity("a", "a@x.org")},
		"no template resource policy": {noPolicy, identity("a", "a@x.org")},
		"policy is not create":        {deny, identity("a", "a@x.org")},
		"no email":                    {creator(), identity("a", "")},
		"long email":                  {creator(), identity("a", strings.Repeat("a", 64)+"@x.org")},
		"long username":               {creator(), identity(strings.Repeat("a", 65), "a@x.org")},
	} {
		if _, err := c.p.NewUser(c.id); !errors.Is(err, useridentity.ErrDenied) {
			t.Errorf("%s: NewUser = %v, want ErrDenied", name, err)
		}
	}
}

func TestAnAdminTemplateIsGivenUnderAnAdminCap(t *testing.T) {
	p := creator()
	p.RoleCap = useridentity.RoleAdmin
	p.Template.Role = useridentity.RoleAdmin
	got, err := p.NewUser(identity("root", "root@x.org"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Role != useridentity.RoleAdmin {
		t.Fatalf("Role = %q, want admin", got.Role)
	}
}

func TestTheSyncAddsAndRemovesOnlyTheDifference(t *testing.T) {
	a, b, c, d := project(), project(), project(), project()
	plan := useridentity.PlanSync([]entity.ProjectID{a, b, c}, []entity.ProjectID{b, c, d, d})
	if !slices.Equal(plan.Add, []entity.ProjectID{d}) {
		t.Errorf("Add = %v, want [%v]", plan.Add, d)
	}
	if !slices.Equal(plan.Remove, []entity.ProjectID{a}) {
		t.Errorf("Remove = %v, want [%v]", plan.Remove, a)
	}
	same := useridentity.PlanSync([]entity.ProjectID{a}, []entity.ProjectID{a})
	if len(same.Add) != 0 || len(same.Remove) != 0 {
		t.Errorf("a plan of equal sets = %+v, want none", same)
	}
}
