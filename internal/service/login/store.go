package loginservice

import (
	"context"
	"net/netip"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/login"
	"github.com/lablup/backend.ai/internal/domain/loginfailure"
)

// Store is what the login reads and writes of the database. Every method runs on the primary:
// the login reads what a revoke, a block and a password change have just written.
type Store interface {
	// Instances lists the instances that are enabled, in the order of their rank.
	Instances(ctx context.Context) ([]login.Instance, error)
	// InstanceBySlug reads an instance, enabled or not.
	InstanceBySlug(ctx context.Context, slug string) (login.Instance, bool, error)
	// InstanceByID reads an instance, enabled or not.
	InstanceByID(ctx context.Context, id entity.AuthProviderID) (login.Instance, bool, error)
	// UserByName reads the user whose email or username is name, compared as it is stored.
	UserByName(ctx context.Context, name string) (login.Facts, bool, error)
	// UserByID reads a user.
	UserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error)
	// OwnUserByID reads the acting user itself, decided by its READ: any other user is Forbidden,
	// except for a superadmin.
	OwnUserByID(ctx context.Context, id entity.UserID) (login.Facts, bool, error)

	// IssueChallenge stores a challenge. The challenges of the same login-start cookie that are
	// stored are removed first, so one login has one challenge. It removes the expired
	// challenges.
	IssueChallenge(ctx context.Context, c login.NewChallenge) error
	// PeekChallenge reads a challenge that has not expired and belongs to the login-start
	// cookie, without using it.
	PeekChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error)
	// ConsumeChallenge deletes and returns a challenge that has not expired and belongs to the
	// login-start cookie. The bool is false for any other.
	ConsumeChallenge(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.Challenge, bool, error)
	// ReissueChallenge gives the newest challenge of the login-start cookie that has not expired
	// a new token and a new expiry. The bool is false when the cookie has none. A challenge
	// of a redirect that has not come back is not one.
	ReissueChallenge(ctx context.Context, r login.Reissue, now time.Time) (login.Challenge, bool, error)

	// Complete ends a login in one transaction: it sets the new password and revokes the other
	// sessions of the user, ends the sessions named, and creates the session and writes the
	// history row, unless the user is at the limit of concurrent sessions, which it answers with
	// the sessions that hold it.
	Complete(ctx context.Context, c login.Completion) (login.Completed, error)
	// ActiveSessions lists the active sessions of the user, the newest first.
	ActiveSessions(ctx context.Context, user entity.UserID, now time.Time) ([]login.SessionSummary, error)
	// RevokeSession revokes the active session of a token and writes a logout history row. Found
	// is false when no such session exists. The answer says which instance the session logged
	// in with and what its IdP gave it, for the logout at the IdP.
	RevokeSession(ctx context.Context, tokenHash []byte, clientIP *netip.Addr, now time.Time) (login.RevokedSession, error)
	// IssueRedirect stores the state of a redirect login. It removes the expired challenges.
	IssueRedirect(ctx context.Context, r login.NewRedirect) error
	// ConsumeRedirect deletes and returns the state of a redirect login that has not expired and
	// belongs to the login-start cookie. The bool is false for any other.
	ConsumeRedirect(ctx context.Context, ref login.ChallengeRef, now time.Time) (login.RedirectState, bool, error)
	// RevokeExternalSessions revokes the active login sessions a back-channel logout names and
	// writes a logout history row for each. It returns how many it revoked.
	RevokeExternalSessions(ctx context.Context, e login.ExternalLogout) (int, error)
	// RecordHistory writes one login history row.
	RecordHistory(ctx context.Context, h login.History) error
	// RehashPassword replaces the stored hash of the password of a user when it is still Old.
	// need_password_change and password_changed_at stay: the password did not change.
	RehashPassword(ctx context.Context, r login.Rehash) error

	// VerifyLoginTOTP checks the code of a login (login.TOTPCheck or login.TOTPEnroll) and
	// records the step of an accepted code. login.TOTPEnroll also activates the key.
	VerifyLoginTOTP(ctx context.Context, v login.TOTPVerification) (login.TOTPVerdict, error)
	// BeginTOTP stores a new key, not activated, for the acting user after the current password
	// (login.TOTPBegin.Decide): login.TOTPWrongPassword, or login.TOTPWrongState for a user that
	// activated a key. A request that acts as another user is Forbidden.
	BeginTOTP(ctx context.Context, b login.TOTPBegin) (login.TOTPVerdict, error)
	// ChangeTOTP checks the code of the acting user and activates the key it began
	// (login.TOTPActivate) or removes the key it activated (login.TOTPDisable). A request that
	// acts as another user is Forbidden.
	ChangeTOTP(ctx context.Context, v login.TOTPVerification) (login.TOTPVerdict, error)
}

// Failures counts the failed logins of a key (`login_failures`).
type Failures interface {
	// Blocked reports whether the key has failed the allowed count and is still blocked.
	Blocked(ctx context.Context, key loginfailure.Key) (bool, error)
	// BlockedOwn is Blocked of the second factor key of the acting user, decided by its READ: the
	// key of another user is Forbidden, except for a superadmin.
	BlockedOwn(ctx context.Context, key loginfailure.Key) (bool, error)
	// Record counts one failed login of the key.
	Record(ctx context.Context, key loginfailure.Key) error
	// Clear forgets the count of the key.
	Clear(ctx context.Context, key loginfailure.Key) error
}

// Identities links the external identity a method verified to a user: `useridentity.Resolver`
// of the store, with the rejections told as a value.
type Identities interface {
	// Resolve finds the user of the identity of the instance by (instance, issuer, subject) and
	// applies the policy of the instance when there is none. An error is a failure of the server.
	Resolve(ctx context.Context, provider entity.AuthProviderID, ext login.External) (login.Resolved, error)
	// Link links the identity to the user that logged in to its existing account again. The answer
	// is ResolvedUser, or ResolvedDenied when the instance has not the policy reauth_link, the user
	// may not be linked, or the identity is linked to another user.
	Link(ctx context.Context, provider entity.AuthProviderID, ext login.External, user entity.UserID) (login.Resolved, error)
}
