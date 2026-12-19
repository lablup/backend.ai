package login

import (
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Unauthorized is the answer to a credential that does not verify, a name that is not a user and
// an instance that does not take the login: the same 401 for each, so the answer tells nothing of
// which it was.
func Unauthorized(op errcode.Operation) error {
	return errcode.NewSystem(ErrorDomain, op, errcode.Unauthorized).WithMsg("the credentials are not valid")
}

// InvalidChallenge is the answer to a challenge that is unknown, expired, used, or sent without the
// login-start cookie of its login.
func InvalidChallenge(op errcode.Operation) error {
	return errcode.NewSystem(ErrorDomain, op, errcode.InvalidInput).WithMsg("the challenge is unknown, expired or used")
}

// NextAfterPassword is what a verified credential leads to.
type NextAfterPassword int

// The steps after a verified credential.
const (
	// NextComplete is the end of the login: the session is created.
	NextComplete NextAfterPassword = iota
	// NextPasswordChange asks for a new password first.
	NextPasswordChange
)

// Next decides the step after a credential that verified and a user that may log in: the user
// whose password must change is asked for a new one before a session exists.
func (f Facts) Next() NextAfterPassword {
	if f.NeedPasswordChange {
		return NextPasswordChange
	}
	return NextComplete
}

// MayLogin is the rule of who logs in (BEP-1087): the user is active, in the ready state and has
// verified the email. Every login path and the session cookie apply it.
func MayLogin(active, ready, emailVerified bool) bool {
	return active && ready && emailVerified
}

// MayLogin reports whether the user may log in.
func (f Facts) MayLogin() bool { return MayLogin(f.Active, f.Ready, f.EmailVerified) }

// NoLoginAllowed reports whether the limit of concurrent logins is 0 or less: the user may not
// log in at all, and ending the sessions it holds does not change that (as in main).
func (f Facts) NoLoginAllowed() bool {
	return f.MaxConcurrentLogins != nil && *f.MaxConcurrentLogins <= 0
}

// AtLimit reports whether a user with active sessions held cannot get another one.
func (f Facts) AtLimit(active int) bool {
	return f.MaxConcurrentLogins != nil && int64(active) >= int64(*f.MaxConcurrentLogins)
}

// EmailDomain returns the domain of an email address in lower case, and false for an address with
// no domain.
func EmailDomain(email string) (string, bool) {
	at := strings.LastIndexByte(email, '@')
	if at < 0 || at == len(email)-1 {
		return "", false
	}
	return strings.ToLower(email[at+1:]), true
}

// MatchesDomain reports whether domain (lower case) is one of the instance domains, compared
// without regard to case.
func (i Instance) MatchesDomain(domain string) bool {
	for _, d := range i.EmailDomains {
		if strings.EqualFold(d, domain) {
			return true
		}
	}
	return false
}

// SessionCredential is a login session and its user as the session cookie authenticator reads
// them.
type SessionCredential struct {
	ID     entity.LoginSessionID
	UserID entity.UserID
	// Active is false for a session that was revoked or invalidated.
	Active         bool
	ExpiresAt      time.Time
	LastAccessedAt *time.Time
	CreatedAt      time.Time
	// UserRole (the value of users.role) and DomainID are those of the user. UserActive is true
	// when the user is active and not deleted.
	UserRole                                 string
	DomainID                                 entity.DomainID
	UserActive, UserReady, UserEmailVerified bool
}

// lastSeen is the last recorded access, or the creation of a session never accessed.
func (c SessionCredential) lastSeen() time.Time {
	if c.LastAccessedAt != nil {
		return *c.LastAccessedAt
	}
	return c.CreatedAt
}

// Valid reports whether the session authenticates a request at now: it is active, has not expired,
// has not been unused for idleLimit and its user is active.
func (c SessionCredential) Valid(now time.Time, idleLimit time.Duration) bool {
	return c.Active && MayLogin(c.UserActive, c.UserReady, c.UserEmailVerified) && now.Before(c.ExpiresAt) && now.Sub(c.lastSeen()) < idleLimit
}

// TouchInterval is how long a session may go without a recorded access: half of idleLimit.
func TouchInterval(idleLimit time.Duration) time.Duration { return idleLimit / 2 }

// NeedsTouch reports whether the last access is to be recorded at now: half of idleLimit has
// passed since the last recorded one.
func (c SessionCredential) NeedsTouch(now time.Time, idleLimit time.Duration) bool {
	return now.Sub(c.lastSeen()) >= TouchInterval(idleLimit)
}

// Candidate is a user a name may stand for, and how the name matched it.
type Candidate struct {
	Facts Facts
	// ExactEmail and ExactUsername are true when the name is the email or the username as stored.
	ExactEmail, ExactUsername bool
}

// PickUser picks the user a name stands for from the candidates, which are those whose email,
// username or lower case email is the name. The exact email comes first, then the exact username,
// and then the one user whose email matches in lower case. Two users that match in lower case only
// are ambiguous: the name is no user, the same answer as an unknown name.
func PickUser(candidates []Candidate) (Facts, bool) {
	for _, c := range candidates {
		if c.ExactEmail {
			return c.Facts, true
		}
	}
	for _, c := range candidates {
		if c.ExactUsername {
			return c.Facts, true
		}
	}
	if len(candidates) == 1 {
		return candidates[0].Facts, true
	}
	return Facts{}, false
}
