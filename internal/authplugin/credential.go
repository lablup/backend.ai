package authplugin

import (
	"context"
	"log/slog"
)

// Credential is what the user entered.
type Credential struct {
	// Username is the entered name. Core counts failures by it.
	Username string
	Password string
}

// LogValue hides the password.
func (c Credential) LogValue() slog.Value {
	return slog.GroupValue(slog.String("username", c.Username))
}

// String hides the password.
func (c Credential) String() string { return "Credential{" + c.Username + "}" }

// GoString hides the password.
func (c Credential) GoString() string { return c.String() }

// The credential form has two inputs, a name and a password. Their labels are the optional
// `username_label` and `password_label` keys of the instance `settings`, which core reads for
// login-options. The settings shape of a credential kind declares them; the plugin does not
// give a label.

// Continuation is the input of the step after InputRequired.
type Continuation struct {
	// Carry is the Carry of the InputRequired the plugin returned.
	Carry []byte
	// Inputs are the values of the Fields of the InputRequired by Name. Do not log them.
	Inputs map[string]string
}

// CredentialMethod verifies an entered credential.
type CredentialMethod interface {
	Method
	// Authenticate verifies the credential. It returns ErrInvalidCredentials for a credential
	// that does not verify and the same error for an unknown account, *InputRequired when the
	// method needs more input, *Rejected, or ErrUnavailable.
	Authenticate(ctx context.Context, c Credential) (Assertion, error)
	// Continue verifies the input that InputRequired asked for. It returns the errors of
	// Authenticate, and *InputRequired again for a further step.
	Continue(ctx context.Context, in Continuation) (Assertion, error)
}
