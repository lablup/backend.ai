// Package webhook is the credential method of the kind webhook (BEP-1101, BEP-1088). It sends
// the entered credential to the server of the customer and takes the answer as the verification.
// The call is synchronous and signed: X-Timestamp holds the time in Unix seconds, and X-Signature
// holds `sha256=` and the hex HMAC-SHA256 of the timestamp, a dot and the request body under the
// signing secret of the instance. The server of the customer refuses a time too far from its own.
// The address is https (http only for a loopback host) and a redirect is not followed. The answer
// is not signed.
//
// A login webhook always denies on a failure, whatever the failure: a connection that fails, a
// timeout, an answer that is not in the format and a status other than the ones below are
// ErrUnavailable, so the login fails and never passes. The answer carries a `status`:
//
//	authenticated        the immutable `subject` and an optional `profile`
//	invalid_credentials  the name or the password does not verify
//	rejected             the account is refused
//	input_required       the `fields` to ask the user for; the next call sends them in `input`
//
// The request and the answer are the temporary contract of tools/webhookstub until BEP-1088
// defines them; the stub and this package are changed together.
//
// It imports internal/authplugin and domain/entityext (depguard rule `authplugin`).
package webhook
