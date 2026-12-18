// Package password is the credential method of the kind password (BEP-1101): it checks the
// password of a user of the database. It imports internal/authplugin only: the users come through
// the Users interface and the check of a stored hash through Checker, both of which the assembly
// gives it, and the kind (its descriptor and settings) is declared where the method is
// configured.
package password

import (
	"context"
	"fmt"

	"github.com/lablup/backend.ai/internal/authplugin"
)

// Issuer is the issuer of the Assertion of the method. The subject is the id of the user.
const Issuer = "password"

// ReasonUserInactive is the reason of the rejection of a user who is not active.
const ReasonUserInactive = "the user is not active"

// User is what the method needs of a user.
type User struct {
	// ID is the id of the user, the subject of the Assertion.
	ID string
	// PasswordHash is nil for a user with no password.
	PasswordHash *string
	// Active is true for a user who may log in.
	Active bool
}

// Users reads the users of the database.
type Users interface {
	// UserByName reads the user whose email or username is name. The bool is false for none.
	UserByName(ctx context.Context, name string) (User, bool, error)
}

// Checker checks a password against a stored hash.
type Checker interface {
	// Verify reports whether plain is the password of the stored hash.
	Verify(hash, plain string) bool
	// Spend does the work of a Verify with no hash, so a name that is no user takes as long as a
	// wrong password.
	Spend(plain string)
}

type method struct {
	users Users
	check Checker
}

// NewMethod returns the credential method over users.
func NewMethod(users Users, check Checker) authplugin.CredentialMethod {
	return &method{users: users, check: check}
}

// Check has nothing to connect to.
func (*method) Check(context.Context) error { return nil }

// Authenticate verifies the password of the user the name entered names. A name that is no user
// and a user with no password take the work of a wrong password and answer the same error.
func (m *method) Authenticate(ctx context.Context, c authplugin.Credential) (authplugin.Assertion, error) {
	u, found, err := m.users.UserByName(ctx, c.Username)
	if err != nil {
		return authplugin.Assertion{}, fmt.Errorf("read the user of the password login: %w", err)
	}
	if !found || u.PasswordHash == nil {
		m.check.Spend(c.Password)
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	if !m.check.Verify(*u.PasswordHash, c.Password) {
		return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
	}
	if !u.Active {
		return authplugin.Assertion{}, &authplugin.Rejected{Reason: ReasonUserInactive}
	}
	return authplugin.Assertion{Issuer: Issuer, Subject: u.ID}, nil
}

// Continue has no extra input to take.
func (*method) Continue(context.Context, authplugin.Continuation) (authplugin.Assertion, error) {
	return authplugin.Assertion{}, authplugin.ErrInvalidCredentials
}
