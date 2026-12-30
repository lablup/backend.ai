package registryclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// The credential kinds a registry login takes.
const (
	KindBasic  = "basic"
	KindToken  = "token"
	KindAWSKey = "aws_key"
)

// ErrUnsupported is the reason of a call the type of the server has no way to make.
var ErrUnsupported = errors.New("the registry type does not support the call")

// Credential is the login of a call. The zero value is no login. It holds secrets: it prints
// as a placeholder, so a log line or an error never shows them.
type Credential struct {
	Kind string
	// Username is the login name of a basic credential, and of a token credential that has
	// one.
	Username string
	// Secret is the password of a basic credential and the token of a token credential.
	Secret          string
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

// IsZero reports whether the call makes no login.
func (c Credential) IsZero() bool { return c == Credential{} }

// String hides the secrets.
func (c Credential) String() string { return "credential(" + c.Kind + ", hidden)" }

// GoString hides the secrets.
func (c Credential) GoString() string { return c.String() }

// Format hides the secrets for every verb.
func (c Credential) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(c.String())) }

// MarshalJSON hides the secrets.
func (c Credential) MarshalJSON() ([]byte, error) { return json.Marshal(c.String()) }

// LogValue hides the secrets in a log record.
func (c Credential) LogValue() slog.Value { return slog.StringValue(c.String()) }

// NewCredential builds the login of a stored credential from its settings and its secret, the
// decrypted JSON objects of the credential kind. A kind a registry login does not use is an
// error.
func NewCredential(kind string, settings, secret json.RawMessage) (Credential, error) {
	c := Credential{Kind: kind}
	var s struct {
		Username    string `json:"username"`
		AccessKeyID string `json:"access_key_id"`
	}
	if err := json.Unmarshal(settings, &s); err != nil {
		return Credential{}, fmt.Errorf("settings of the %s credential: %w", kind, err)
	}
	var k struct {
		Password        string `json:"password"`
		Token           string `json:"token"`
		SecretAccessKey string `json:"secret_access_key"`
		SessionToken    string `json:"session_token"`
	}
	if err := json.Unmarshal(secret, &k); err != nil {
		return Credential{}, fmt.Errorf("secret of the %s credential: %w", kind, err)
	}
	switch kind {
	case KindBasic:
		c.Username, c.Secret = s.Username, k.Password
	case KindToken:
		c.Username, c.Secret = s.Username, k.Token
	case KindAWSKey:
		c.AccessKeyID, c.SecretAccessKey, c.SessionToken = s.AccessKeyID, k.SecretAccessKey, k.SessionToken
	default:
		return Credential{}, fmt.Errorf("the %s credential has no registry login", kind)
	}
	return c, nil
}

// Target is the registry namespace a call reaches.
type Target struct {
	// Registry is the id of the server the target was read from. A call that writes the answer
	// back names it.
	Registry entity.ContainerRegistryID
	// CredentialUpdatedAt is when the credential of the target was last changed.
	CredentialUpdatedAt time.Time
	// Type is the type of the container registry server (`harbor2`).
	Type string
	URL  string
	// SSLVerify is false for a server whose certificate is not checked.
	SSLVerify         bool
	Namespace         string
	ServerSettings    entityext.Settings
	NamespaceSettings entityext.Settings
	// Credential is the login of the namespace. The zero value is no login.
	Credential Credential
}

// Image is one tag of a repository the registry holds.
type Image struct {
	// Repository is the name of the repository below the namespace.
	Repository   string
	Tag          string
	Architecture string
	ConfigDigest string
	SizeBytes    int64
	Labels       map[string]string
	// Entrypoint and Cmd are those of the image config, empty where the image has none and nil
	// where the value cannot be read.
	Entrypoint []string
	Cmd        []string
}

// Stop is a reason the scan cannot go on whatever the number of attempts: the registry
// refuses the login or the settings of the namespace are wrong.
type Stop struct {
	Code    string
	Message string
}

// The codes of a Stop. A scan whose last failure has one of these fails at once; any other
// failure is tried again until the deadline of the scan.
const (
	StopAuth         = "auth_failed"
	StopSettings     = "invalid_settings"
	StopUnconfigured = "unconfigured"
)

// StopCodes returns the codes of a Stop.
func StopCodes() []string { return []string{StopAuth, StopSettings, StopUnconfigured} }

// Page is what one call of ScanPage read.
type Page struct {
	Images []Image
	// Skipped is the number of images the page left out as their names do not match.
	Skipped int
	// Failed is the number of images the page failed to read.
	Failed int
	// Next is the cursor of the next page, empty after the last page.
	Next string
	// Stop is set when the scan stops for good; the other fields are then unused.
	Stop *Stop
}

// ScanRequest is one call of ScanPage: one page of the whole namespace after Cursor, or the
// one image and tag named by Reference.
type ScanRequest struct {
	Target    Target
	Reference string
	Cursor    string
}

// Scanner reads the images of a registry namespace. An error that is not a Stop in a Page is
// transient and the scan tries again.
type Scanner interface {
	ScanPage(ctx context.Context, req ScanRequest) (Page, error)
}

// Quota is the storage quota of a namespace in the registry. Limit is nil when there is none.
type Quota struct {
	LimitBytes *int64
}

// QuotaClient reads and changes the storage quota of a namespace in the registry. An error
// carries the reason the registry gave.
type QuotaClient interface {
	Quota(ctx context.Context, t Target) (Quota, error)
	SetQuota(ctx context.Context, t Target, limitBytes int64) error
	DeleteQuota(ctx context.Context, t Target) error
}

// Reacher asks the registry which namespaces of the server the login of the target reaches.
type Reacher interface {
	// Reach returns the names of the namespaces. The Namespace of the target is not used. The
	// bool is false when the registry refuses the login.
	Reach(ctx context.Context, t Target) ([]string, bool, error)
}

// TagDeleter deletes a tag of a repository in the registry. A tag the registry does not have
// is deleted already and is no error. A type with no delete is ErrUnsupported. Nothing calls it
// yet.
type TagDeleter interface {
	// DeleteTag deletes the tag of the repository below the namespace of the target.
	DeleteTag(ctx context.Context, t Target, repository, tag string) error
}

// Client is every call.
type Client interface {
	Scanner
	QuotaClient
	Reacher
	TagDeleter
}
