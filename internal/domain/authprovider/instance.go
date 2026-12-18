package authprovider

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// Kind is the entity kind of the entity extensions of a login method instance. It is the same
// value as `authplugin.Kind`; the app checks that they agree.
const Kind entityext.Kind = "auth_provider"

// The sizes of the columns and the limits of a list.
const (
	MaxSlugLength     = 64
	MaxKindLength     = 64
	MaxNameLength     = 256
	MaxGroupLength    = 256
	MaxACRs           = 32
	MaxEmailDomains   = 32
	MaxGroupProjects  = 256
	MaxBulkItems      = 100
	maxEmailDomainLen = 253
)

// The values of provisioning.
const (
	ProvisioningDeny             = "deny"
	ProvisioningReauthLink       = "reauth_link"
	ProvisioningTrustedEmailLink = "trusted_email_link"
)

// isName reports whether v is lower case letters, digits, hyphens and underscores, a letter first.
func isName(v string) bool {
	for i := 0; i < len(v); i++ {
		c := v[i]
		letter := c >= 'a' && c <= 'z'
		if letter || (i > 0 && (c >= '0' && c <= '9' || c == '-' || c == '_')) {
			continue
		}
		return false
	}
	return v != ""
}

// GroupProject is a value of the group claim and the project it maps to.
type GroupProject struct {
	Group     string
	ProjectID entity.ProjectID
}

// Addresses are the addresses an instance registers at the IdP. An empty one does not apply to
// the kind, or the server has no public address.
type Addresses struct {
	Callback          string
	BackchannelLogout string
}

// Instance is a login method instance as the layers exchange it. Settings holds the public
// values of the entity extension named by Kind and no secret.
type Instance struct {
	ID                     entity.AuthProviderID
	Slug                   string
	Kind                   string
	Name                   string
	Rank                   int32
	Enabled                bool
	Provisioning           string
	RequireApproval        bool
	RoleCap                string
	RequireSecondFactor    bool
	AllowedACRs            []string
	TrustEmail             bool
	EmailDomains           []string
	CreateDomainID         *entity.DomainID
	CreateRole             *string
	CreateResourcePolicyID *entity.ResourcePolicyID
	GroupClaim             *string
	GroupProjects          []GroupProject
	Settings               entityext.Settings
	// SecretFields are the names of the secret fields that have a stored value, in name order.
	SecretFields []string
	Addresses    Addresses
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// CreateInput is the input of a create.
type CreateInput struct {
	Slug string
	Kind string
	Name string
	// Rank is the position in the login list.
	Rank int32
	// Enabled is nil for the default, true.
	Enabled *bool
	// Provisioning is empty for the default, deny.
	Provisioning        string
	RequireApproval     bool
	RoleCap             string
	RequireSecondFactor bool
	AllowedACRs         []string
	TrustEmail          bool
	EmailDomains        []string
	// CreateDomainID, CreateRole and CreateResourcePolicyID are the template of a user the
	// first login creates.
	CreateDomainID         *entity.DomainID
	CreateRole             *string
	CreateResourcePolicyID *entity.ResourcePolicyID
	GroupClaim             *string
	GroupProjects          []GroupProject
	// Settings is the JSON object of the settings of the entity extension.
	Settings json.RawMessage
	// Secret is the JSON object of the secret values; nil for none.
	Secret json.RawMessage
}

// WithDefaults returns the input with the defaults of a field left out: provisioning deny and
// role cap user.
func (in CreateInput) WithDefaults() CreateInput {
	if in.Provisioning == "" {
		in.Provisioning = ProvisioningDeny
	}
	if in.RoleCap == "" {
		in.RoleCap = RoleUser
	}
	return in
}

// Validate checks the input of a create after WithDefaults: the sizes and the format of the
// values, the reserved slug and kind, and the creation template. The entity extension checks
// the settings and the secret.
func (in CreateInput) Validate() error {
	if err := checkPattern(errcode.Create, "slug", in.Slug, MaxSlugLength); err != nil {
		return err
	}
	if err := checkPattern(errcode.Create, "kind", in.Kind, MaxKindLength); err != nil {
		return err
	}
	if err := checkLength(errcode.Create, "name", in.Name, MaxNameLength); err != nil {
		return err
	}
	if in.Settings == nil {
		return Invalid(errcode.Create, "settings is required")
	}
	if err := CheckCreate(in.Slug, in.Kind); err != nil {
		return err
	}
	if err := checkProvisioning(errcode.Create, in.Provisioning); err != nil {
		return err
	}
	if err := checkLists(errcode.Create, listsOf{acrs: in.AllowedACRs, domains: in.EmailDomains, claim: in.GroupClaim, projects: in.GroupProjects}); err != nil {
		return err
	}
	role := ""
	if in.CreateRole != nil {
		role = *in.CreateRole
	}
	return CheckTemplateIDs(errcode.Create, Template{
		Provisioning: in.Provisioning, CreateRole: role, RoleCap: in.RoleCap,
		HasDomain: in.CreateDomainID != nil, HasPolicy: in.CreateResourcePolicyID != nil,
	})
}

// UpdateInput is the input of an update. A field that is omitted stays. The kind and the slug
// do not change.
type UpdateInput struct {
	Name                *string
	Rank                *int32
	Enabled             *bool
	Provisioning        *string
	RequireApproval     *bool
	RoleCap             *string
	RequireSecondFactor *bool
	// AllowedACRs, EmailDomains and GroupProjects replace the whole list; nil leaves it.
	AllowedACRs            *[]string
	TrustEmail             *bool
	EmailDomains           *[]string
	CreateDomainID         patch.Value[entity.DomainID]
	CreateRole             patch.Value[string]
	CreateResourcePolicyID patch.Value[entity.ResourcePolicyID]
	GroupClaim             patch.Value[string]
	GroupProjects          *[]GroupProject
	// Settings replaces the settings whole; nil leaves them.
	Settings json.RawMessage
	// Secret holds the secret keys to change: a key that is left out stays and a key sent as
	// null is removed. Nil leaves the secret.
	Secret json.RawMessage
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.Rank == nil && in.Enabled == nil && in.Provisioning == nil &&
		in.RequireApproval == nil && in.RoleCap == nil && in.RequireSecondFactor == nil &&
		in.AllowedACRs == nil && in.TrustEmail == nil && in.EmailDomains == nil &&
		in.CreateDomainID.IsOmitted() && in.CreateRole.IsOmitted() && in.CreateResourcePolicyID.IsOmitted() &&
		in.GroupClaim.IsOmitted() && in.GroupProjects == nil && in.Settings == nil && in.Secret == nil
}

// ChangesTemplate reports whether the input sets a field of the creation template or the role
// cap, so the result has to be checked as a whole.
func (in UpdateInput) ChangesTemplate() bool {
	return in.Provisioning != nil || in.RoleCap != nil || !in.CreateDomainID.IsOmitted() ||
		!in.CreateRole.IsOmitted() || !in.CreateResourcePolicyID.IsOmitted()
}

// Validate checks the sizes and the format of the values of the input.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		if err := checkLength(errcode.Update, "name", *in.Name, MaxNameLength); err != nil {
			return err
		}
	}
	if in.Provisioning != nil {
		if err := checkProvisioning(errcode.Update, *in.Provisioning); err != nil {
			return err
		}
	}
	if v, ok := in.GroupClaim.Get(); ok {
		if err := checkLength(errcode.Update, "group_claim", v, MaxGroupLength); err != nil {
			return err
		}
	}
	var acrs, domains []string
	if in.AllowedACRs != nil {
		acrs = *in.AllowedACRs
	}
	if in.EmailDomains != nil {
		domains = *in.EmailDomains
	}
	var projects []GroupProject
	if in.GroupProjects != nil {
		projects = *in.GroupProjects
	}
	return checkLists(errcode.Update, listsOf{acrs: acrs, domains: domains, projects: projects})
}

// UpdateItem is one instance of a partial bulk update.
type UpdateItem struct {
	ID    entity.AuthProviderID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.AuthProviderID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each instance once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.AuthProviderID) error {
	switch {
	case len(ids) == 0:
		return Invalid(op, "no login method instance is named")
	case len(ids) > MaxBulkItems:
		return Invalid(op, fmt.Sprintf("%d login method instances are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.AuthProviderID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return Invalid(op, fmt.Sprintf("login method instance %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Template is the creation template of an instance as CheckTemplateIDs reads it: HasDomain and
// HasPolicy tell whether create_domain_id and create_resource_policy_id are set.
type Template struct {
	Provisioning, CreateRole, RoleCap string
	HasDomain, HasPolicy              bool
}

// CheckTemplateIDs checks the creation template as a whole: CheckTemplate and, when
// provisioning is create, the domain and the resource policy that go with the role. The
// database checks the same rule (`ck_auth_providers_create_template`).
func CheckTemplateIDs(op errcode.Operation, t Template) error {
	if err := CheckTemplate(op, t.Provisioning, t.CreateRole, t.RoleCap); err != nil {
		return err
	}
	if t.Provisioning == ProvisioningCreate && !t.HasDomain {
		return Invalid(op, "create_domain_id is required when provisioning is create")
	}
	if t.Provisioning == ProvisioningCreate && !t.HasPolicy {
		return Invalid(op, "create_resource_policy_id is required when provisioning is create")
	}
	return nil
}

// NormalizeEmailDomains returns the domains in lower case. An empty domain, one with an at sign
// or a space, and one over the length of a DNS name is invalid input.
func NormalizeEmailDomains(op errcode.Operation, domains []string) ([]string, error) {
	out := make([]string, len(domains))
	for i, d := range domains {
		d = strings.ToLower(strings.TrimSpace(d))
		if d == "" || len(d) > maxEmailDomainLen || strings.ContainsAny(d, "@ \t\r\n") {
			return nil, Invalid(op, fmt.Sprintf("email_domains[%d] is not a domain", i))
		}
		out[i] = d
	}
	return out, nil
}

// listsOf are the list fields of an instance, checked together.
type listsOf struct {
	acrs, domains []string
	claim         *string
	projects      []GroupProject
}

func checkLists(op errcode.Operation, l listsOf) error {
	acrs, domains, claim, projects := l.acrs, l.domains, l.claim, l.projects
	if len(acrs) > MaxACRs {
		return Invalid(op, fmt.Sprintf("allowed_acrs has %d values, over the limit %d", len(acrs), MaxACRs))
	}
	if len(domains) > MaxEmailDomains {
		return Invalid(op, fmt.Sprintf("email_domains has %d values, over the limit %d", len(domains), MaxEmailDomains))
	}
	if _, err := NormalizeEmailDomains(op, domains); err != nil {
		return err
	}
	if claim != nil {
		if err := checkLength(op, "group_claim", *claim, MaxGroupLength); err != nil {
			return err
		}
	}
	if len(projects) > MaxGroupProjects {
		return Invalid(op, fmt.Sprintf("group_projects has %d entries, over the limit %d", len(projects), MaxGroupProjects))
	}
	seen := make(map[GroupProject]struct{}, len(projects))
	for i, p := range projects {
		if err := checkLength(op, fmt.Sprintf("group_projects[%d].group", i), p.Group, MaxGroupLength); err != nil {
			return err
		}
		if _, ok := seen[p]; ok {
			return Invalid(op, fmt.Sprintf("group_projects[%d] repeats a pair", i))
		}
		seen[p] = struct{}{}
	}
	return nil
}

func checkProvisioning(op errcode.Operation, v string) error {
	switch v {
	case ProvisioningDeny, ProvisioningReauthLink, ProvisioningTrustedEmailLink, ProvisioningCreate:
		return nil
	}
	return Invalid(op, "provisioning is not deny, reauth_link, trusted_email_link or create")
}

func checkPattern(op errcode.Operation, field, v string, limit int) error {
	if len(v) < 1 || len(v) > limit || !isName(v) {
		return Invalid(op, fmt.Sprintf("%s is 1 to %d lower case letters, digits, hyphens and underscores, a letter first", field, limit))
	}
	return nil
}

func checkLength(op errcode.Operation, field, v string, limit int) error {
	if n := utf8.RuneCountInString(v); n < 1 || n > limit {
		return Invalid(op, fmt.Sprintf("%s has %d characters, not between 1 and %d", field, n, limit))
	}
	return nil
}

// Invalid is the invalid input error of an operation on a login method instance.
func Invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// HasIdentities is the conflict of a purge of an instance that external accounts are linked to.
func HasIdentities() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("external accounts are linked to the login method instance: turn it off instead")
}

// KindMissing is the error of a kind that is not registered.
func KindMissing(name entityext.Name) error {
	return errcode.NewEntity(Type(), errcode.Read, errcode.NotFound).WithMsg("the login method kind " + string(name) + " is not registered")
}
