package login

import (
	"context"
	"encoding/json"
)

// Form is how a login method takes its credential.
type Form string

// The forms of a login method.
const (
	FormCredential Form = "credential"
	FormRedirect   Form = "redirect"
	FormRequest    Form = "request"
)

// ReasonUserInactive is the reason of the rejection of a user who is not active.
const ReasonUserInactive = "the user is not active"

// FailureClass tells why a login method did not verify a credential.
type FailureClass string

// The failures a login method reports as a value. Any other error of a method is an error of the
// server.
const (
	// FailureInvalidCredentials is a name or a secret that does not verify.
	FailureInvalidCredentials FailureClass = "invalid_credentials"
	// FailureRejected is an account the method refuses although the credential verified.
	FailureRejected FailureClass = "rejected"
	// FailureUnavailable is a method that cannot be reached.
	FailureUnavailable FailureClass = "unavailable"
)

// Failure is a credential the method did not verify.
type Failure struct {
	Class FailureClass
	// Reason is why the account is rejected, for FailureRejected.
	Reason string
	// Err is the error of the method, for FailureUnavailable.
	Err error
}

// External is the identity an external method verified: the account at the IdP, not a user.
type External struct {
	Issuer  string
	Subject string
	Profile ExternalProfile
	// Claims are the raw claims of the IdP by name.
	Claims map[string]json.RawMessage
	// RefreshToken is the refresh token the IdP issued. Empty for none.
	RefreshToken string
	// ACR is the authentication context class the IdP reported, empty for none: a class in the
	// allow list of the instance stands for a second factor already done.
	ACR string
}

// ExternalProfile is what the IdP says about the account. A value it does not send is empty.
type ExternalProfile struct {
	Username      string
	Email         string
	EmailVerified bool
	FullName      string
}

// InputRequest is a method that needs more input before it verifies: the fields to ask for and
// what the method keeps for the next call.
type InputRequest struct {
	Prompt string
	Fields []InputField
	// Carry is the method's own state. The login stores it encrypted and gives it back.
	Carry []byte
}

// Verdict is the answer of a method to a credential: the subject it verified (the id of the
// user of the built-in password method), the external identity it verified, the input it still
// needs, or the failure.
type Verdict struct {
	Subject  string
	External *External
	Input    *InputRequest
	Failure  *Failure
}

// Method is the login method of an instance as the login calls it.
type Method interface {
	// Form tells how the method takes its credential.
	Form() Form
	// Authenticate verifies a name and a secret. A credential that does not verify is a Failure of
	// the verdict, and an error is a failure of the server.
	Authenticate(ctx context.Context, username, password string) (Verdict, error)
	// Continue verifies the input an earlier verdict asked for. carry is the Carry of its
	// InputRequest. The result is that of Authenticate.
	Continue(ctx context.Context, carry []byte, inputs map[string]string) (Verdict, error)
}

// Methods makes the methods of the instances from the kinds of the login methods.
type Methods interface {
	// Enabled reports whether the kind is registered and enabled.
	Enabled(kind string) bool
	// Open makes the method of the instance. It fails for a kind that is not registered.
	Open(inst Instance) (Method, error)
}
