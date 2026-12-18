package authplugin

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Descriptor is what core reads of a kind without configuring it.
type Descriptor struct {
	// Name is the kind, the value of `auth_providers.kind` and the name in the Registry.
	Name entityext.Name
	// Settings is the shape of the `settings` of an instance. Required.
	Settings entityext.Shape
	// Secret is the shape of the `secret` of an instance. Nil for a kind that takes none.
	Secret entityext.Shape
	// Claims are the claim names the kind provides in Assertion.Claims. The creation template
	// and the membership sync of an instance name them.
	Claims []string
	// Disableable is CannotDisable for a kind an operator may not disable (the built-in password
	// of the superadmin).
	Disableable entityext.Disableability
}

// Config is one `auth_providers` row as a plugin gets it.
type Config struct {
	// Slug is the slug of the instance. The callback address of a redirect method holds it.
	Slug string
	// Settings is the validated `settings` of the row.
	Settings entityext.Settings
	// Secret is the decrypted `secret` of the row as a JSON object, validated against the secret
	// shape. Nil when the row has none.
	Secret json.RawMessage
}

// Provider is one kind of login method.
type Provider interface {
	// Descriptor declares the kind. It is the same value on every call.
	Descriptor() Descriptor
	// Configure makes the Method of one instance. The Method is one of CredentialMethod,
	// RedirectMethod and RequestMethod (FormOf). Configure opens no connection: Check does.
	Configure(env Env, cfg Config) (Method, error)
}

// Method is a configured instance. Core calls Configure again when the row changes.
type Method interface {
	// Check tests the configuration against the outside: it connects, binds or reads the
	// discovery document. It is the "test the connection" of the admin screen and writes
	// nothing.
	Check(ctx context.Context) error
}

// Form is how the browser reaches a Method.
type Form string

// The forms. The list of the login options shows credential and redirect.
const (
	FormCredential Form = "credential"
	FormRedirect   Form = "redirect"
	FormRequest    Form = "request"
)

// FormOf returns the form of m. A Method that is none of the three, or more than one, is an
// error.
func FormOf(m Method) (Form, error) {
	var forms []Form
	if _, ok := m.(CredentialMethod); ok {
		forms = append(forms, FormCredential)
	}
	if _, ok := m.(RedirectMethod); ok {
		forms = append(forms, FormRedirect)
	}
	if _, ok := m.(RequestMethod); ok {
		forms = append(forms, FormRequest)
	}
	if len(forms) != 1 {
		return "", fmt.Errorf("auth plugin: a method is exactly one of a credential, a redirect and a request method, not %d", len(forms))
	}
	return forms[0], nil
}
