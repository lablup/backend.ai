package login

import (
	"encoding/json"
	"net/netip"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Status is the status of a login step. The values are those of `login_challenges.status` and of
// the LoginStatus of the API, except StatusRedirect, which a challenge row holds while the browser
// is at the IdP and no API answers.
type Status string

// The statuses.
const (
	StatusAuthenticated          Status = "authenticated"
	StatusSecondFactorRequired   Status = "second_factor_required"
	StatusSecondFactorSetup      Status = "second_factor_setup_required"
	StatusInputRequired          Status = "input_required"
	StatusPasswordChangeRequired Status = "password_change_required"
	StatusLinkRequired           Status = "link_required"
	StatusSessionLimit           Status = "session_limit"
	StatusRedirect               Status = "redirect"
)

// Superadmin is the value of `users.role` of a superadmin.
const Superadmin = "superadmin"

// ErrorDomain is the domain of the errors of the login.
const ErrorDomain errcode.ErrorDomain = "auth"

// Step is the answer to a login request. Only the members of its status are filled.
type Step struct {
	Status Status
	// Challenge is the plain challenge of the next request. Empty when Status is
	// StatusAuthenticated.
	Challenge string
	ExpiresAt *time.Time
	// Sessions are the active sessions of the user, for StatusSessionLimit.
	Sessions []SessionSummary
	// TOTP is the key to enroll, for StatusSecondFactorSetup.
	TOTP *TOTPEnrollment
	// Prompt and Fields are what StatusInputRequired asks the user for.
	Prompt string
	Fields []InputField
	// Link is the external account that waits to be linked, for StatusLinkRequired.
	Link *Link
}

// InputField is an input a method asks the user for.
type InputField struct {
	Name   string
	Label  string
	Secret bool
}

// Link is the external account of a link_required step: the issuer and the name the IdP gives
// the account, nil when it gives none.
type Link struct {
	Issuer      string
	AccountName *string
}

// SessionSummary is a login session of a user as the session_limit step shows it.
type SessionSummary struct {
	ID entity.LoginSessionID
	// ClientType is the name of the login client type. Nil when the session has none.
	ClientType *string
	// ClientIP is the address the session logged in from, masked by the client IP masking policy.
	// Nil when it is not known or the policy drops it.
	ClientIP       *string
	CreatedAt      time.Time
	LastAccessedAt *time.Time
}

// Cookie is the value and the expiry of a cookie the login issues.
type Cookie struct {
	Value   string
	Expires time.Time
}

// Result is the answer of a login request: the step and the cookies to issue. Start is the new
// login-start cookie, set while steps remain after a login. Session is the session cookie, set
// with StatusAuthenticated; the answer then expires the login-start cookie too.
type Result struct {
	Step    Step
	Start   *Cookie
	Session *Cookie
}

// Instance is a login method instance (`auth_providers`) as the login reads it.
type Instance struct {
	ID      entity.AuthProviderID
	Slug    string
	Name    string
	Kind    string
	Enabled bool
	// RequireSecondFactor is the instance setting that asks every user of it for a second factor.
	RequireSecondFactor bool
	// AllowedACRs are the ACRs of the IdP that stand for a second factor already done: a login
	// with one of them asks for none.
	AllowedACRs []string
	// EmailDomains are the domains the instance is picked for (discover), as stored.
	EmailDomains []string
	Settings     entityext.Settings
	// Secret is the decrypted `secret` of the instance as a JSON object. Every read of an instance
	// fills it, the list too. Nil for none. Do not log it.
	Secret json.RawMessage
}

// Option is a login method instance on the login screen.
type Option struct {
	Slug string
	Name string
	// Redirect is true for a redirect form and false for a credential form.
	Redirect      bool
	UsernameLabel *string
	PasswordLabel *string
}

// Facts are what the login reads of a user.
type Facts struct {
	ID       entity.UserID
	DomainID entity.DomainID
	// Email is the account name of a TOTP key in an authenticator app.
	Email string
	// Role is users.role.
	Role string
	// IsSuperadmin is true when `users.role` is Superadmin.
	IsSuperadmin bool
	// PasswordHash is nil for a user with no password.
	PasswordHash *string
	// Active is users.is_active, Ready is users.state = 'ready' and EmailVerified is
	// users.email_verified. MayLogin decides from the three.
	Active, Ready, EmailVerified bool
	NeedPasswordChange           bool
	// TOTPActivated is true when the user enrolled a TOTP key.
	TOTPActivated bool
	// MaxConcurrentLogins is the most active sessions the user may have. Nil is no limit.
	MaxConcurrentLogins *int32
}

// Challenge is a login challenge row that a request used up.
type Challenge struct {
	Status     Status
	ProviderID entity.AuthProviderID
	// UserID is nil for a login that has not verified a credential yet (StatusInputRequired) and
	// for the first link_required step, which no account is bound to yet.
	UserID *entity.UserID
	// Carry is what the login keeps for the next step, decrypted: the TOTP key of
	// StatusSecondFactorSetup in base32, or the state of StatusInputRequired. Nil for none.
	Carry []byte
	// External is what the IdP gave the login that this step continues. Zero for a login with no IdP.
	External ExternalSession
	// Link is the external account of a link_required step. Nil for any other step.
	Link *PendingLink
}

// NewChallenge is a challenge to store.
type NewChallenge struct {
	TokenHash       []byte
	StartCookieHash []byte
	ProviderID      entity.AuthProviderID
	// UserID is nil for a step before the user is known (StatusInputRequired, and the first
	// link_required step).
	UserID *entity.UserID
	Status Status
	// Carry is stored encrypted: the TOTP key of StatusSecondFactorSetup in base32, or the state of
	// StatusInputRequired. Nil for none.
	Carry     []byte
	CreatedAt time.Time
	ExpiresAt time.Time
	// External is kept with the step for the session its login ends with.
	External ExternalSession
	// Link is the external account a link_required step waits to link.
	Link *PendingLink
}

// Input is the input of the first request of a login with a credential method.
type Input struct {
	Slug     string
	Username string
	Password string
	// Challenge is the challenge of a link_required step: the credential then logs in to the
	// account the external account is linked to. Empty for a plain login.
	Challenge string
	// Start is the login-start cookie of the browser, read when Challenge is not empty.
	Start string
}

// ContinueInput is the input of a step after the first request. The status of the challenge says
// which field is read.
type ContinueInput struct {
	Challenge string
	// Code is read for StatusSecondFactorRequired and StatusSecondFactorSetup.
	Code *string
	// Inputs are the values of the fields of StatusInputRequired by name.
	Inputs map[string]string
	// NewPassword is read for StatusPasswordChangeRequired.
	NewPassword *string
	// EndSessionIDs is read for StatusSessionLimit.
	EndSessionIDs []entity.LoginSessionID
	// ConfirmLink is read for StatusLinkRequired: true links the external account to the account
	// that logged in, false ends the login.
	ConfirmLink *bool
}

// Completion is the input of the end of a login: the new password of a password change, the
// sessions to end, and the session to create.
type Completion struct {
	UserID     entity.UserID
	ProviderID entity.AuthProviderID
	// Now is the time of the login: the session is active until SessionExpiresAt, and the
	// sessions that expired before Now do not count to the limit.
	Now time.Time
	// SessionTokenHash and SessionExpiresAt describe the session to create.
	SessionTokenHash []byte
	SessionExpiresAt time.Time
	// ClientIP is the address of the login. Nil when the request has none.
	ClientIP *netip.Addr
	// NewPasswordHash is the hash of the new password. Nil keeps the password. A new password also
	// revokes the other sessions of the user.
	NewPasswordHash *string
	// EndSessionIDs are the sessions of the user to end before the limit is checked.
	EndSessionIDs []entity.LoginSessionID
	// External is what the IdP gave the login; the session keeps it.
	External ExternalSession
}

// Completed is the answer of the end of a login: the new session, or, when the user is at the
// limit of concurrent sessions, the sessions that hold it.
type Completed struct {
	// NoLoginAllowed is true when the limit of concurrent logins of the user is 0: nothing was
	// written.
	NoLoginAllowed bool
	// UserGone is true when the user no longer exists: nothing was written.
	UserGone bool
	// Created is true when the session was created.
	Created bool
	// Sessions are the active sessions of the user, set when Created is false.
	Sessions []SessionSummary
}

// HistoryResult is the result a login history row records.
type HistoryResult string

// The results the login writes.
const (
	HistorySuccess            HistoryResult = "success"
	HistoryInvalidCredentials HistoryResult = "failed_invalid_credentials"
	HistoryUserInactive       HistoryResult = "failed_user_inactive"
	HistoryBlocked            HistoryResult = "failed_blocked"
	HistoryRejectedByPolicy   HistoryResult = "failed_rejected_by_policy"
	HistoryLogout             HistoryResult = "logout"
	HistoryEvicted            HistoryResult = "evicted"
	HistoryRevokedByUser      HistoryResult = "revoked_by_user"
)

// History is a login history row to write.
type History struct {
	UserID   entity.UserID
	DomainID entity.DomainID
	Result   HistoryResult
	// FailReason is the reason of a failed login. Empty for none.
	FailReason string
	ClientIP   *netip.Addr
}

// ChallengeRef names a challenge by the hash of its text and the hash of the login-start cookie
// of the browser that may use it.
type ChallengeRef struct {
	TokenHash       []byte
	StartCookieHash []byte
}

// Reissue is the replacement of the challenge of a login: the challenge of the login-start
// cookie gets a new token and a new expiry, and the earlier text stops working.
type Reissue struct {
	StartCookieHash []byte
	NewTokenHash    []byte
	ExpiresAt       time.Time
}
