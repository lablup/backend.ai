package containerregistry

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"log/slog"
)

const webhookSecretBytes = 32

// WebhookSecret is a webhook secret Backend.AI generated. The plain value is shown once, to
// the operator who enters it in the sender (Harbor); the store keeps only Hash.
type WebhookSecret struct {
	plain string
	hash  []byte
}

// NewWebhookSecret generates a 256-bit random secret (BEP-1093 token rule).
func NewWebhookSecret() (WebhookSecret, error) {
	b := make([]byte, webhookSecretBytes)
	if _, err := rand.Read(b); err != nil {
		return WebhookSecret{}, fmt.Errorf("generate a webhook secret: %w", err)
	}
	plain := base64.RawURLEncoding.EncodeToString(b)
	return WebhookSecret{plain: plain, hash: WebhookHash(plain)}, nil
}

// Plain is the value to show once.
func (s WebhookSecret) Plain() string { return s.plain }

// Hash is the value of `webhook_secret_hash`.
func (s WebhookSecret) Hash() []byte { return append([]byte(nil), s.hash...) }

// String hides the value.
func (s WebhookSecret) String() string { return "WebhookSecret(hidden)" }

// GoString hides the value.
func (s WebhookSecret) GoString() string { return s.String() }

// LogValue hides the value.
func (s WebhookSecret) LogValue() slog.Value { return slog.StringValue(s.String()) }

// WebhookHash is the SHA-256 hash of a webhook secret as sent by the sender.
func WebhookHash(presented string) []byte {
	h := sha256.Sum256([]byte(presented))
	return h[:]
}

// VerifyWebhook compares the value a webhook request sent with the stored hash in constant
// time. A registry with no stored hash (nil) or one of another length accepts nothing, and so
// does an empty value.
func VerifyWebhook(stored []byte, presented string) bool {
	if len(stored) != sha256.Size || presented == "" {
		return false
	}
	return subtle.ConstantTimeCompare(stored, WebhookHash(presented)) == 1
}
