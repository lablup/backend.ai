package login

import (
	"strings"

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

// NeedsSecondFactor reports whether the login needs a second factor: the user enrolled TOTP or the
// instance asks every user for one.
func (f Facts) NeedsSecondFactor(instanceRequires bool) bool {
	return f.TOTPActivated || instanceRequires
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
