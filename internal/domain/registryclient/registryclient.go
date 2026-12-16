package registryclient

import (
	"context"

	"github.com/lablup/backend.ai/internal/domain/entityext"
)

// Target is the registry namespace a call reaches.
type Target struct {
	// Type is the type of the container registry server (`harbor2`).
	Type string
	URL  string
	// SSLVerify is false for a server whose certificate is not checked.
	SSLVerify         bool
	Namespace         string
	ServerSettings    entityext.Settings
	NamespaceSettings entityext.Settings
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

// Client is both calls.
type Client interface {
	Scanner
	QuotaClient
}
