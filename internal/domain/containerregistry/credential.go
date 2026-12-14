package containerregistry

import (
	"log/slog"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

const (
	maxPrincipal = 255
	maxSecret    = 1024
)

// Credential is the login a registry uses. The registry refers to it by `credential_id`.
// Secret is the plaintext: the store keeps it through internal/store/common/secretcol and
// no response or log holds it.
type Credential struct {
	Type CredentialType
	// Principal is the username, the account name of a token (may be empty) or the access key.
	Principal string
	// Secret is the password, the access token or the secret access key.
	Secret string
}

// Check checks a credential before it is stored: a known type, a secret, and a principal
// where the type has one (basic and aws_key).
func (c Credential) Check() entityext.FieldErrors {
	var errs entityext.FieldErrors
	switch c.Type {
	case CredentialBasic, CredentialAWSKey:
		if c.Principal == "" {
			errs = append(errs, entityext.FieldError{Path: "principal", Rule: "required", Msg: "is required by this credential type"})
		}
	case CredentialToken:
	case CredentialNone:
		return entityext.FieldErrors{{Path: "type", Rule: "required", Msg: "is required"}}
	default:
		return entityext.FieldErrors{{Path: "type", Rule: "enum", Msg: "must be basic, token or aws_key"}}
	}
	if len(c.Principal) > maxPrincipal {
		errs = append(errs, entityext.FieldError{Path: "principal", Rule: "maxLength", Msg: "is over 255 bytes"})
	}
	if c.Secret == "" {
		errs = append(errs, entityext.FieldError{Path: "secret", Rule: "required", Msg: "is required"})
	}
	if len(c.Secret) > maxSecret {
		errs = append(errs, entityext.FieldError{Path: "secret", Rule: "maxLength", Msg: "is over 1024 bytes"})
	}
	return errs
}

// String hides the secret.
func (c Credential) String() string { return "Credential(" + string(c.Type) + ", secret hidden)" }

// GoString hides the secret.
func (c Credential) GoString() string { return c.String() }

// LogValue hides the secret.
func (c Credential) LogValue() slog.Value { return slog.StringValue(c.String()) }
