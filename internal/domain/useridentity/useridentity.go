package useridentity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Provisioning is what an instance does with an external account that has no link.
type Provisioning string

// The provisioning policies, the values of `auth_providers.provisioning`.
const (
	// Deny rejects. It is the default.
	Deny Provisioning = "deny"
	// ReauthLink asks the user to log in to the existing account, then links.
	ReauthLink Provisioning = "reauth_link"
	// TrustedEmailLink links to the user that has the verified email of the account.
	TrustedEmailLink Provisioning = "trusted_email_link"
	// Create makes a user from the creation template of the instance.
	Create Provisioning = "create"
)

// Profile is what the IdP says about the account. A value it does not send is empty.
type Profile struct {
	Username      string
	Email         string
	EmailVerified bool
	FullName      string
}

// Identity is the account a login method plugin verified. Issuer and Subject name it;
// Subject is immutable at the issuer, so the user is found by them and never by the email.
type Identity struct {
	Issuer  string
	Subject string
	Profile Profile
	// Claims are the raw claims of the IdP by name. The membership sync reads the claim the
	// instance names.
	Claims map[string]json.RawMessage
	// RefreshToken is the refresh token the IdP issued. The login replaces the stored one with
	// it; empty clears it.
	RefreshToken string
}

// The limits of the columns `user_identities.issuer` and `user_identities.subject`, in characters.
const (
	MaxIssuerLength  = 2048
	MaxSubjectLength = 512
)

// ErrInvalidIdentity is the error of an identity that names no account or does not fit the columns.
var ErrInvalidIdentity = errors.New("useridentity: invalid identity")

// Validate checks that the identity names an account that fits the columns.
func (i Identity) Validate() error {
	switch {
	case i.Issuer == "":
		return fmt.Errorf("%w: the issuer is required", ErrInvalidIdentity)
	case i.Subject == "":
		return fmt.Errorf("%w: the subject is required", ErrInvalidIdentity)
	case utf8.RuneCountInString(i.Issuer) > MaxIssuerLength:
		return fmt.Errorf("%w: the issuer is over %d characters", ErrInvalidIdentity, MaxIssuerLength)
	case utf8.RuneCountInString(i.Subject) > MaxSubjectLength:
		return fmt.Errorf("%w: the subject is over %d characters", ErrInvalidIdentity, MaxSubjectLength)
	}
	return nil
}

// AccountName is the name the external account is shown by: the username, else the email, else
// empty when the IdP sends neither.
func (i Identity) AccountName() string {
	if i.Profile.Username != "" {
		return i.Profile.Username
	}
	return i.Profile.Email
}

// Groups returns the values of the claim as a list of strings: a claim that is a string is one
// value, a claim that is a list of strings is each. A claim that is missing, empty or of any
// other shape has no values, so the sync removes what the instance gave.
func (i Identity) Groups(claim string) []string {
	if claim == "" {
		return nil
	}
	raw, ok := i.Claims[claim]
	if !ok {
		return nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err == nil {
		return nonEmpty([]string{one})
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err == nil {
		return nonEmpty(many)
	}
	return nil
}

func nonEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// Template is the creation template of an instance.
type Template struct {
	DomainID         *entity.DomainID
	ResourcePolicyID *entity.ResourcePolicyID
}

// Provider is the policy of a login method instance that core reads: the common columns of
// `auth_providers`.
type Provider struct {
	ID      entity.AuthProviderID
	Slug    string
	Enabled bool
	// Provisioning is what the instance does with an account that has no link.
	Provisioning Provisioning
	// RequireApproval makes a created user inactive until an administrator approves it.
	RequireApproval bool
	// TrustEmail and EmailDomains are the conditions of TrustedEmailLink.
	TrustEmail   bool
	EmailDomains []string
	// Template is read when Provisioning is Create.
	Template Template
	// GroupClaim is the name of the claim that lists the groups of the user. Empty: no sync.
	GroupClaim string
}

// Errors of a login that the instance or the state of the user rejects.
var (
	// ErrDenied is a rejection by the policy of the instance: the policy is deny, the account
	// has no user to link, the email is not trusted or the user is excluded from a link. The
	// answer is the same 401 as an unknown user.
	ErrDenied = errors.New("the instance does not let this account in")
	// ErrConflict is a creation that did not happen because the username or the email of the
	// account belongs to a user. The answer is the same 401 as ErrDenied.
	ErrConflict = errors.New("the username or the email of the account belongs to another user")
	// ErrApprovalPending is the login of a user that the first login created inactive. The
	// user exists and the login works once an administrator activates it.
	ErrApprovalPending = errors.New("the user waits for the approval of an administrator")
	// ErrInactive is the login of a user that is not active and does not wait for approval.
	ErrInactive = errors.New("the user is not active")
	// ErrOwnershipUnverified is the ErrDenied of a link by email to an account whose ownership
	// of the email is not verified and that has an external identity.
	ErrOwnershipUnverified = fmt.Errorf("%w: the ownership of the email of the account is not verified and the account has an external identity", ErrDenied)
)

// UserError is ErrInactive, ErrApprovalPending or ErrOwnershipUnverified of a known user: UserID
// is the user the login history records. ErrOwnershipUnverified is the 401 of the policy
// (`failed_rejected_by_policy`), the same answer as ErrDenied. It matches its Err with errors.Is.
type UserError struct {
	Err    error
	UserID entity.UserID
}

func (e *UserError) Error() string { return e.Err.Error() }

func (e *UserError) Unwrap() error { return e.Err }

// TrustsEmail reports whether the instance takes the email of the identity as proof of the
// account: the trust setting is on, the IdP verified the email and its domain is in the list.
// An empty list matches no domain.
func (p Provider) TrustsEmail(i Identity) bool {
	if !p.TrustEmail || !i.Profile.EmailVerified {
		return false
	}
	e, ok := splitEmail(i.Profile.Email)
	if !ok {
		return false
	}
	for _, d := range p.EmailDomains {
		if strings.EqualFold(d, e.domain) {
			return true
		}
	}
	return false
}

type emailParts struct{ local, domain string }

func splitEmail(email string) (emailParts, bool) {
	at := strings.LastIndexByte(email, '@')
	if at <= 0 || at == len(email)-1 {
		return emailParts{}, false
	}
	return emailParts{local: email[:at], domain: email[at+1:]}, true
}

// Account is what the decision reads of a user.
type Account struct {
	ID       entity.UserID
	DomainID entity.DomainID
	// Superadmin is true for the role superadmin.
	Superadmin bool
	// Active is `users.is_active`; Ready is true when the state is ready.
	Active bool
	Ready  bool
	// HasIdentity is true when the user has an identity of the instance.
	HasIdentity bool
	// AwaitsApproval is true when the first login of the instance created the user and it was
	// never changed since: no administrator has activated or deactivated it.
	AwaitsApproval bool
}

// CheckLogin checks that the user may log in: a user that is not ready is the same as an
// unknown one (ErrDenied). An inactive one is ErrApprovalPending when it awaits the approval and
// ErrInactive otherwise, both as a UserError.
func (a Account) CheckLogin() error {
	switch {
	case !a.Ready:
		return ErrDenied
	case !a.Active && a.AwaitsApproval:
		return &UserError{Err: ErrApprovalPending, UserID: a.ID}
	case !a.Active:
		return &UserError{Err: ErrInactive, UserID: a.ID}
	}
	return nil
}

// CheckLinkable checks that the user may get a link: a superadmin and a user that has an
// identity of the instance already are excluded, and the user must be able to log in.
func (a Account) CheckLinkable() error {
	if a.Superadmin || a.HasIdentity {
		return ErrDenied
	}
	return a.CheckLogin()
}

// EmailAccount is what a link by email reads of the account with its row locked.
type EmailAccount struct {
	ID entity.UserID
	// EmailMatches is true when the email of the account is still the one of the identity.
	EmailMatches      bool
	OwnershipVerified bool
	// HasExternalIdentity is true when the user has an identity of any instance.
	HasExternalIdentity bool
}

// LinkByEmail decides the link of the account by email. takeOver is true when the link is the
// first proof of who owns the account: the password, the TOTP key, the SSH keys, the login
// sessions and the tokens it has are removed with the link, and the ownership of the email becomes verified. An account with
// an external identity and no verified ownership is ErrOwnershipUnverified, a UserError with
// the user.
func (a EmailAccount) LinkByEmail() (takeOver bool, err error) {
	switch {
	case !a.EmailMatches:
		return false, ErrDenied
	case a.OwnershipVerified:
		return false, nil
	case a.HasExternalIdentity:
		return false, &UserError{Err: ErrOwnershipUnverified, UserID: a.ID}
	}
	return true, nil
}

// NewUser is what a creation takes from the identity and the template.
type NewUser struct {
	Username string
	Email    string
	FullName string
	// Active is false when the instance requires approval.
	Active bool
	// EmailVerified is always true: an instance of the policy create is the administrator's
	// choice to let the accounts of its IdP in, and MayLogin needs a verified email. Linking to
	// an existing user by email still needs the IdP to verify it (`Provider.TrustsEmail`).
	EmailVerified bool
	// EmailOwnershipVerified is what the IdP said about Email. It does not affect the login; a
	// share offered to an email address is answered only by a user with it.
	EmailOwnershipVerified bool
}

// The limits of the columns `users.username` and `users.email`, in characters.
const (
	maxUsernameLength = 64
	maxEmailLength    = 64
	maxFullNameLength = 64
)

// NewUser returns the user a first login creates. The username is the one the IdP sends, else
// the part of the email before the `@`. A full name over the column limit is cut. The email is required. The template must be complete: a
// user a login creates has the role `user`. Any failure is ErrDenied: the instance
// does not create the user.
func (p Provider) NewUser(i Identity) (NewUser, error) {
	if p.Provisioning != Create {
		return NewUser{}, ErrDenied
	}
	t := p.Template
	if t.DomainID == nil || t.ResourcePolicyID == nil {
		return NewUser{}, errors.Join(ErrDenied, errors.New("the creation template is incomplete"))
	}
	email := i.Profile.Email
	parts, ok := splitEmail(email)
	if !ok || utf8.RuneCountInString(email) > maxEmailLength {
		return NewUser{}, errors.Join(ErrDenied, errors.New("the account has no usable email"))
	}
	username := i.Profile.Username
	if username == "" {
		username = parts.local
	}
	if n := utf8.RuneCountInString(username); n == 0 || n > maxUsernameLength {
		return NewUser{}, errors.Join(ErrDenied, errors.New("the account has no usable username"))
	}
	return NewUser{Username: username, Email: email, FullName: truncate(i.Profile.FullName, maxFullNameLength), Active: !p.RequireApproval, EmailVerified: true,
		EmailOwnershipVerified: i.Profile.EmailVerified}, nil
}

// truncate cuts s to n characters.
func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// SyncPlan is the change of the memberships an instance made.
type SyncPlan struct {
	Add    []entity.ProjectID
	Remove []entity.ProjectID
}

// PlanSync returns what to add and what to remove so that the projects the instance made the
// user a member of (have) become the projects the groups map to (want). A project in want that
// the user is a member of by other means is the caller's to leave out of Add.
func PlanSync(have, want []entity.ProjectID) SyncPlan {
	var plan SyncPlan
	held := make(map[entity.ProjectID]bool, len(have))
	for _, id := range have {
		held[id] = true
	}
	wanted := make(map[entity.ProjectID]bool, len(want))
	for _, id := range want {
		if wanted[id] {
			continue
		}
		wanted[id] = true
		if !held[id] {
			plan.Add = append(plan.Add, id)
		}
	}
	for _, id := range have {
		if !wanted[id] {
			plan.Remove = append(plan.Remove, id)
		}
	}
	return plan
}

// Kind is how a Result found the user.
type Kind string

// The kinds of a Result.
const (
	// KindExisting is a user found by the link of the identity.
	KindExisting Kind = "existing"
	// KindLinked is a user the identity was linked to now.
	KindLinked Kind = "linked"
	// KindCreated is a user the first login created.
	KindCreated Kind = "created"
	// KindLinkRequired is an identity with no link under the policy reauth_link: the login asks
	// the user to log in to the existing account, then calls Link.
	KindLinkRequired Kind = "link_required"
)

// Result is the user an identity is, or the step that has to come first.
type Result struct {
	Kind Kind
	// UserID is the user. It is zero for KindLinkRequired.
	UserID entity.UserID
	// Account is the external account to show for KindLinkRequired.
	Account Prompt
}

// Prompt is the external account that waits to be linked: the issuer and the name of the
// account, empty when the IdP gives none.
type Prompt struct {
	Issuer      string
	AccountName string
}

// ResolveInput is the input of Resolver.Resolve.
type ResolveInput struct {
	// Provider is the instance that verified the identity.
	Provider entity.AuthProviderID
	Identity Identity
}

// LinkInput is the input of Resolver.Link.
type LinkInput struct {
	Provider entity.AuthProviderID
	Identity Identity
	// User is the user that logged in to the existing account again and confirmed the link.
	User entity.UserID
}

// Resolver tells which user an identity is. Both operations run as one transaction and sync the
// memberships of the instance of a user they return.
type Resolver interface {
	// Resolve finds the user of the identity by (instance, issuer, subject) and applies the
	// policy of the instance when there is none: reauth_link returns KindLinkRequired, a
	// trusted_email_link links, create creates the user, deny rejects. A login of a linked
	// user replaces its stored refresh token. A rejection is ErrInvalidIdentity, ErrDenied,
	// ErrConflict, ErrApprovalPending (a created user stays inactive; a later login of it is
	// ErrApprovalPending too), ErrInactive or ErrOwnershipUnverified (trusted_email_link to an
	// account with an external identity and no verified ownership of its email; 401,
	// `failed_rejected_by_policy`). The last three are a UserError.
	Resolve(ctx context.Context, in ResolveInput) (Result, error)
	// Link links the identity to the user after the login step reauth_link asked for. It
	// rejects with ErrDenied when the instance does not have the policy reauth_link, the user
	// is excluded, or the identity is linked to another user.
	Link(ctx context.Context, in LinkInput) (Result, error)
}
