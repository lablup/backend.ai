package containerregistry

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	maxURL        = 512
	pathURL       = "url"
	pathWebhook   = "webhook_secret"
	schemeSep     = "://"
	defaultScheme = "http://"
)

// Input is what a create or an update of a registry gives the checks.
type Input struct {
	// Type is the entity extension name.
	Type entityext.Name
	URL  string
	// Namespace is nil when the registry has none.
	Namespace *string
	// Settings is the JSON object of `settings`; nil is `{}`.
	Settings json.RawMessage
	// Credential is the type of the credential the registry refers to; CredentialNone is
	// anonymous access.
	Credential CredentialType
	// WebhookSecret is true when the write asks for a webhook secret.
	WebhookSecret bool
}

// Validate checks a write of a registry (op is errcode.Create or Update) before the store
// writes: the entity extension and its settings through reg, then the URL, the namespace, the
// credential type and the webhook secret. It returns the settings to store. A failure is
// errcode.InvalidInput and FieldErrors in the chain holds the field paths.
func Validate(reg *entityext.Registry[Spec], op errcode.Operation, in Input) (entityext.Settings, error) {
	raw := in.Settings
	if raw == nil {
		raw = json.RawMessage(`{}`)
	}
	settings, err := reg.Validate(op, in.Type, raw, nil)
	if err != nil {
		return entityext.Settings{}, err
	}
	def, ok := reg.Get(in.Type)
	if !ok {
		return entityext.Settings{}, invalid(op, fmt.Sprintf("unknown container registry entity extension %q", in.Type))
	}
	var errs entityext.FieldErrors
	errs = append(errs, CheckURL(in.URL)...)
	errs = append(errs, def.Spec.CheckNamespace(in.Namespace)...)
	errs = append(errs, def.Spec.CheckCredential(in.Credential)...)
	if in.WebhookSecret && !def.Spec.Webhook {
		errs = append(errs, entityext.FieldError{Path: pathWebhook, Rule: "forbidden", Msg: "this entity extension receives no webhook"})
	}
	if len(errs) > 0 {
		return entityext.Settings{}, invalid(op, "invalid container registry").Wrap(errs)
	}
	return settings, nil
}

// CheckURL checks the URL of a registry: at most 512 bytes, no blank, a host, and the scheme
// http or https when it has one (main accepts a URL without a scheme).
func CheckURL(s string) entityext.FieldErrors {
	bad := func(msg string) entityext.FieldErrors {
		return entityext.FieldErrors{{Path: pathURL, Rule: "format", Msg: msg}}
	}
	if s == "" {
		return entityext.FieldErrors{{Path: pathURL, Rule: "required", Msg: "is required"}}
	}
	if len(s) > maxURL {
		return bad("is over 512 bytes")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return bad("must not hold a blank")
	}
	probe := s
	if !strings.Contains(probe, schemeSep) {
		probe = defaultScheme + probe
	}
	u, err := url.Parse(probe)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return bad("must be an http or https URL with a host")
	}
	return nil
}

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewSystem(ErrorDomain, op, errcode.InvalidInput).WithMsg(msg)
}
