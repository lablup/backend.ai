package authplugin

import (
	"errors"
	"fmt"
)

// ErrInvalidCredentials is the error of a credential or a callback that does not verify: a wrong
// password, an unknown account or an invalid code. Core answers it as it answers an unknown user.
var ErrInvalidCredentials = errors.New("invalid credentials")

// ErrUnavailable is the error of an IdP that cannot be reached or answers with a failure that is
// not a refusal. It is not counted as a failed login.
var ErrUnavailable = errors.New("external login method unavailable")

// ErrRevoked is the error of Refresher: the IdP no longer accepts the account (blocked, deleted
// or the refresh token revoked). Core revokes the sessions and the tokens of the user.
var ErrRevoked = errors.New("external account revoked")

// ErrUndecided is the error of Refresher: the plugin needs a refresh token and the Session has
// none, because the identity has none (the IdP issued none, or the account never logged in). Core neither revokes nor counts it as
// unavailable: it leaves `recheck_unavailable_count` as it is (no reset, no increase), sets
// `rechecked_at` and checks again at the next interval.
var ErrUndecided = errors.New("the account cannot be rechecked without a refresh token")

// Rejected is the error of an IdP that verified the request and refused the account: the account
// is blocked or has no right to log in. Reason is for the history and is shown to no one.
type Rejected struct {
	Reason string
	Err    error
}

func (e *Rejected) Error() string {
	s := "rejected by the external login method"
	if e.Reason != "" {
		s += ": " + e.Reason
	}
	if e.Err != nil {
		s += ": " + e.Err.Error()
	}
	return s
}

// Unwrap returns the cause.
func (e *Rejected) Unwrap() error { return e.Err }

// Field is an input the user is asked for.
type Field struct {
	// Name is the key of the value in Continuation.Inputs.
	Name  string
	Label string
	// Secret is true when the screen hides what the user types.
	Secret bool
}

// InputRequired is the error of Authenticate and Continue that asks for more input (a code, a
// new password). Core keeps Carry encrypted and gives it back to Continue with the input.
type InputRequired struct {
	// Prompt is the text shown with the fields.
	Prompt string
	Fields []Field
	// Carry is what the plugin needs to continue. Core does not read it.
	Carry []byte
}

func (e *InputRequired) Error() string {
	return fmt.Sprintf("the external login method requires %d more input fields", len(e.Fields))
}
