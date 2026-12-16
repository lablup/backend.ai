package notificationchannel

import (
	"encoding/json"
	"fmt"
	"net/mail"
	"net/url"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Kind is the entity kind of the entity extensions of a notification channel (BEP-1096). It is
// the kind the worker reads the enabled states with.
const Kind entityext.Kind = "notification_channel"

// The names of the entity extensions.
const (
	Webhook entityext.Name = "webhook"
	Email   entityext.Name = "email"
)

// Spec is what the notification channel reads of an entity extension. The entity extensions
// have no data of their own: the worker sends by the name.
type Spec struct{}

// Registry is the registry of the entity extensions of a notification channel.
type Registry = entityext.Registry[Spec]

const (
	maxPort       = 65535
	minStatusCode = 100
	maxStatusCode = 599
)

type webhookSettings struct {
	URL                string            `json:"url" description:"http or https URL the message is posted to"`
	ContentType        string            `json:"content_type,omitempty" description:"Content-Type of the request" default:"application/json"`
	Headers            map[string]string `json:"headers,omitempty" description:"headers of the request, by name"`
	TimeoutSeconds     int               `json:"timeout_seconds,omitempty" description:"seconds the request may take" default:"30"`
	SuccessStatusCodes []int             `json:"success_status_codes,omitempty" description:"status codes that count as a success; 200, 201, 202 and 204 when left out"`
}

type webhookSecret struct {
	SigningKey string            `json:"signing_key,omitempty" description:"key of the HMAC-SHA256 signature of the body"`
	Headers    map[string]string `json:"headers,omitempty" description:"headers of the request that carry a credential, by name"`
}

type emailSettings struct {
	SMTPHost        string   `json:"smtp_host" description:"host of the SMTP server"`
	SMTPPort        int      `json:"smtp_port" description:"port of the SMTP server, 1 to 65535"`
	UseTLS          bool     `json:"use_tls,omitempty" description:"whether the connection uses TLS" default:"true"`
	TimeoutSeconds  int      `json:"timeout_seconds,omitempty" description:"seconds the send may take" default:"30"`
	FromEmail       string   `json:"from_email" description:"address the message is sent from"`
	ToEmails        []string `json:"to_emails" description:"addresses the message is sent to, at least one"`
	SubjectTemplate string   `json:"subject_template,omitempty" description:"template of the subject"`
	Username        string   `json:"username,omitempty" description:"user of the SMTP login; the secret then needs the password"`
}

type emailSecret struct {
	Password string `json:"password,omitempty" description:"password of the SMTP login"`
}

// NewRegistry returns the registry with the built-in entity extensions: webhook and email.
func NewRegistry() (*Registry, error) {
	webhook, err := entityext.NewShape(webhookRules)
	if err != nil {
		return nil, err
	}
	webhookSecretShape, err := entityext.NewShape[webhookSecret](nil)
	if err != nil {
		return nil, err
	}
	email, err := entityext.NewShape(emailRules)
	if err != nil {
		return nil, err
	}
	emailSecretShape, err := entityext.NewShape[emailSecret](nil)
	if err != nil {
		return nil, err
	}
	r := entityext.NewRegistry[Spec](Kind)
	for _, e := range []entityext.Extension[Spec]{
		{Name: Webhook, Settings: webhook, Secret: webhookSecretShape},
		{Name: Email, Settings: email, Secret: emailSecretShape},
	} {
		if err := r.Register(e); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func fieldInvalid(path, msg string) entityext.FieldError {
	return entityext.FieldError{Path: path, Rule: "invalid", Msg: msg}
}

func webhookRules(v webhookSettings) entityext.FieldErrors {
	var errs entityext.FieldErrors
	if u, err := url.Parse(v.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fieldInvalid("url", "must be an http or https URL"))
	}
	if v.TimeoutSeconds < 0 {
		errs = append(errs, fieldInvalid("timeout_seconds", "must not be negative"))
	}
	for i, c := range v.SuccessStatusCodes {
		if c < minStatusCode || c > maxStatusCode {
			errs = append(errs, fieldInvalid(fmt.Sprintf("success_status_codes[%d]", i), fmt.Sprintf("must be a status code, %d to %d", minStatusCode, maxStatusCode)))
		}
	}
	for name := range v.Headers {
		if !validHeaderName(name) {
			errs = append(errs, fieldInvalid("headers", "a header name is not valid"))
			break
		}
	}
	return errs
}

func emailRules(v emailSettings) entityext.FieldErrors {
	var errs entityext.FieldErrors
	if strings.TrimSpace(v.SMTPHost) == "" {
		errs = append(errs, fieldInvalid("smtp_host", "must not be empty"))
	}
	if v.SMTPPort < 1 || v.SMTPPort > maxPort {
		errs = append(errs, fieldInvalid("smtp_port", fmt.Sprintf("must be 1 to %d", maxPort)))
	}
	if v.TimeoutSeconds < 0 {
		errs = append(errs, fieldInvalid("timeout_seconds", "must not be negative"))
	}
	if _, err := mail.ParseAddress(v.FromEmail); err != nil {
		errs = append(errs, fieldInvalid("from_email", "must be an email address"))
	}
	if len(v.ToEmails) == 0 {
		errs = append(errs, fieldInvalid("to_emails", "needs at least one address"))
	}
	for i, a := range v.ToEmails {
		if _, err := mail.ParseAddress(a); err != nil {
			errs = append(errs, fieldInvalid(fmt.Sprintf("to_emails[%d]", i), "must be an email address"))
		}
	}
	return errs
}

// validHeaderName reports whether name is a token of an HTTP header name.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		c := name[i]
		if c <= ' ' || c >= 0x7f || strings.ContainsRune(`()<>@,;:\"/[]?={}`, rune(c)) {
			return false
		}
	}
	return true
}

// CheckPair returns invalid input when the settings and the secret of a channel of the type do
// not fit together: an email login with a user needs the password. The settings and the secret
// have passed the shapes of the entity extension. A nil secret is no secret.
func CheckPair(op errcode.Operation, name entityext.Name, settings entityext.Settings, secret json.RawMessage) error {
	if name != Email {
		return nil
	}
	s, err := entityext.DecodeSettings[emailSettings](settings)
	if err != nil {
		return Invalid(op, "the email settings do not decode")
	}
	if s.Username == "" {
		return nil
	}
	var sec emailSecret
	if secret != nil {
		if err := json.Unmarshal(secret, &sec); err != nil {
			return Invalid(op, "the email secret does not decode")
		}
	}
	if sec.Password == "" {
		return Invalid(op, "settings.username needs secret.password")
	}
	return nil
}

// MergeSecret applies an update of the secret to the stored one: a key of patch that is not
// null replaces the key, one that is null removes it, and a key that patch leaves out stays.
// current is the stored JSON object, nil for none. The result is nil when no key is left.
func MergeSecret(op errcode.Operation, current, patch json.RawMessage) (json.RawMessage, error) {
	merged := map[string]json.RawMessage{}
	if current != nil {
		if err := json.Unmarshal(current, &merged); err != nil {
			return nil, errcode.NewEntity(Type(), op, errcode.Internal).Wrap(err)
		}
	}
	var changes map[string]json.RawMessage
	if err := json.Unmarshal(patch, &changes); err != nil || changes == nil {
		return nil, Invalid(op, "secret must be an object")
	}
	for k, v := range changes {
		if string(v) == "null" {
			delete(merged, k)
			continue
		}
		merged[k] = v
	}
	if len(merged) == 0 {
		return nil, nil
	}
	return json.Marshal(merged)
}

// SecretFields returns the names of the keys of a stored secret that have a value, in name
// order. A nil secret has none.
func SecretFields(secret json.RawMessage) ([]string, error) {
	out := []string{}
	if secret == nil {
		return out, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(secret, &m); err != nil {
		return nil, errcode.NewEntity(Type(), errcode.Read, errcode.Internal).Wrap(err)
	}
	for k, v := range m {
		if string(v) != "null" {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out, nil
}
