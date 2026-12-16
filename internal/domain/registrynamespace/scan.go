package registrynamespace

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// MaxReferenceLength is the size of the `reference` column in characters.
const MaxReferenceLength = 512

// harborEventPush is the type of the Harbor event that makes a scan.
const harborEventPush = "PUSH_ARTIFACT"

// secretBytes is the size of a webhook secret: 256 bits.
const secretBytes = 32

// ScanState is the state of a scan.
type ScanState string

// The states of a scan.
const (
	ScanPending   ScanState = "pending"
	ScanRunning   ScanState = "running"
	ScanSucceeded ScanState = "succeeded"
	ScanFailed    ScanState = "failed"
)

// ScanDesiredState is the result the worker works towards.
type ScanDesiredState string

// The desired states of a scan. ScanNoRequest is the empty value of a finished scan.
const (
	ScanNoRequest        ScanDesiredState = ""
	ScanDesiredSucceeded ScanDesiredState = "succeeded"
)

// Scan is one scan of a namespace: the whole namespace, or the one image and tag of Reference.
type Scan struct {
	ID          entity.ContainerRegistryNamespaceScanID
	NamespaceID entity.ContainerRegistryNamespaceID
	// Reference is nil for a scan of the whole namespace.
	Reference    *string
	ScannedCount int
	SkippedCount int
	FailedCount  int
	DesiredState ScanDesiredState
	State        ScanState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ScanType is the entity type of a scan.
func ScanType() entity.Type { return entity.ContainerRegistryNamespaceScanKind{}.FieldType() }

// ScanInput is the input of a scan request. A nil Reference scans the whole namespace.
type ScanInput struct {
	Reference *string
}

// Validate checks the input.
func (in ScanInput) Validate() error {
	if in.Reference == nil {
		return nil
	}
	n := len([]rune(*in.Reference))
	if n < 1 || n > MaxReferenceLength {
		return invalid(errcode.Create, fmt.Sprintf("reference must be 1 to %d characters", MaxReferenceLength))
	}
	return nil
}

// ScanListInput is the input of the list of the scans under several namespaces.
type ScanListInput struct {
	Namespaces []entity.ContainerRegistryNamespaceID
	Page       query.Page
	Skip       query.Skip
}

// ScanList is the page of the scans under one namespace, the latest first.
type ScanList struct {
	NamespaceID entity.ContainerRegistryNamespaceID
	Page        query.Result[Scan]
}

// The server types by what they support.
const (
	typeLocal   = "local"
	typeHarbor2 = "harbor2"
)

// SupportsScan reports whether a server of the type is scanned: every type but local.
func SupportsScan(typ string) bool { return typ != typeLocal }

// SupportsWebhook reports whether a server of the type receives a webhook.
func SupportsWebhook(typ string) bool { return typ == typeHarbor2 }

// SupportsQuota reports whether a server of the type has a storage quota.
func SupportsQuota(typ string) bool { return typ == typeHarbor2 }

// ScanOperation is the request of a scan, decided on the namespace.
func ScanOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "scan_container_registry_namespace", errcode.Create)}
}

// GetScanOperation is the read of one scan, decided on the namespace of the scan.
func GetScanOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionRead, "get_container_registry_namespace_scan", errcode.Read)}
}

// ListScansOperation is the list of the scans under namespaces.
func ListScansOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: operation(rbac.PermissionRead, "list_container_registry_namespace_scans", errcode.Read)}
}

// IssueWebhookSecretOperation is the issue of a webhook secret, decided on the namespace.
func IssueWebhookSecretOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "issue_container_registry_namespace_webhook_secret", errcode.Update)}
}

// GetQuotaOperation is the read of the quota in the registry, decided on the entity type as
// a whole: a superadmin and a monitor pass.
func GetQuotaOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionRead, "get_container_registry_namespace_quota", errcode.Read)}
}

// UpdateQuotaOperation is the set and the removal of the quota, decided like GetQuotaOperation.
func UpdateQuotaOperation() rbac.GlobalOp {
	return rbac.GlobalOp{Operation: operation(rbac.PermissionUpdate, "update_container_registry_namespace_quota", errcode.Update)}
}

// QuotaChange is a change of the quota the audit entry records: a set to LimitBytes, or the
// removal of the quota when Delete is set.
type QuotaChange struct {
	LimitBytes int64
	Delete     bool
}

// AuditDetail is the detail of the audit entry of the change. The entry is written before the
// call to the registry, which follows the commit.
func (c QuotaChange) AuditDetail() string {
	if c.Delete {
		return "delete the quota; the registry call follows"
	}
	return fmt.Sprintf("set the quota to %d bytes; the registry call follows", c.LimitBytes)
}

// ScanNotReady is the conflict of a scan of a namespace that is not ready or whose server is
// not.
func ScanNotReady(code errcode.Operation) error {
	return errcode.NewEntity(ScanType(), code, errcode.Conflict).WithMsg("the container registry namespace is not ready")
}

// ScanOff is the conflict of a scan of a server whose type has no scan or whose entity
// extension is turned off.
func ScanOff(code errcode.Operation, typ string) error {
	return errcode.NewEntity(ScanType(), code, errcode.Conflict).WithMsg(fmt.Sprintf("the %s registry type is not scanned or is turned off", typ))
}

// NoWebhook is the invalid input of a webhook secret for a server whose type receives none.
func NoWebhook(typ string) error {
	return invalid(errcode.Update, fmt.Sprintf("the %s registry type receives no webhook", typ))
}

// NoQuota is the conflict of a quota call on a server whose type has none.
func NoQuota(code errcode.Operation, typ string) error {
	return errcode.NewEntity(Type(), code, errcode.Conflict).WithMsg(fmt.Sprintf("the %s registry type has no quota", typ))
}

// QuotaFailed is the error of a registry that refused a quota call, with its reason.
func QuotaFailed(code errcode.Operation, reason string) error {
	return errcode.NewEntity(Type(), code, errcode.Internal).WithMsg("the registry failed the quota call: " + reason)
}

// WebhookUnauthorized is the answer to a webhook whose secret is missing or wrong, and to a
// namespace that does not exist.
func WebhookUnauthorized() error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Unauthorized).WithMsg("the webhook secret is missing or wrong")
}

// WebhookNamespaceMismatch is the invalid input of an event whose namespace is not the row's.
func WebhookNamespaceMismatch() error {
	return invalid(errcode.Create, "the namespace of the event differs from the namespace of the row")
}

// WebhookWriteMissing is the answer to a verified push event: the scan for it cannot be
// written, as the API server has no write that takes no user.
func WebhookWriteMissing() error {
	return errcode.NewEntity(ScanType(), errcode.Create, errcode.NotImplemented).WithMsg("a webhook cannot write a scan yet")
}

// WebhookSecret is a secret and the SHA-256 hash that is stored.
type WebhookSecret struct {
	Value string
	Hash  []byte
}

// NewWebhookSecret returns a random secret of 256 bits in hex, read from r (crypto/rand.Reader
// in the server).
func NewWebhookSecret(r io.Reader) (WebhookSecret, error) {
	b := make([]byte, secretBytes)
	if _, err := io.ReadFull(r, b); err != nil {
		return WebhookSecret{}, errcode.NewEntity(Type(), errcode.Update, errcode.Internal).WithMsg("read random bytes: " + err.Error())
	}
	value := hex.EncodeToString(b)
	return WebhookSecret{Value: value, Hash: HashSecret(value)}, nil
}

// RandomSource is the reader of the random bytes of a secret.
func RandomSource() io.Reader { return rand.Reader }

// HashSecret returns the 32 bytes of the SHA-256 of the secret.
func HashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// SecretMatches reports whether the header is the secret whose hash is stored. A header or a
// hash that is empty never matches.
func SecretMatches(header string, stored []byte) bool {
	if header == "" || len(stored) == 0 {
		return false
	}
	return subtle.ConstantTimeCompare(HashSecret(header), stored) == 1
}

// WebhookEvent is what a scan needs of a Harbor webhook body.
type WebhookEvent struct {
	Type       string
	Namespace  string
	Repository string
	Tags       []string
}

// IsPush reports whether the event makes scans.
func (e WebhookEvent) IsPush() bool { return e.Type == harborEventPush }

// References returns the reference of each tag, `<repository>:<tag>`, each once, with no
// empty tag.
func (e WebhookEvent) References() []string {
	seen := make(map[string]struct{}, len(e.Tags))
	out := make([]string, 0, len(e.Tags))
	for _, tag := range e.Tags {
		if tag == "" {
			continue
		}
		ref := strings.TrimSuffix(e.Repository, ":") + ":" + tag
		if _, ok := seen[ref]; ok {
			continue
		}
		seen[ref] = struct{}{}
		out = append(out, ref)
	}
	return out
}

// ScanLifecycleState returns the state of a scan as the history rows write it.
func ScanLifecycleState(s ScanState) lifecycle.State { return lifecycle.State(s) }

// IssuedSecret is the answer of the issue of a webhook secret: the secret, shown once, and the
// namespace that has its hash.
type IssuedSecret struct {
	Secret    string
	Namespace Namespace
}

// WebhookInput is a Harbor webhook as the store sees it: the namespace of the path, the
// Authorization header and the event.
type WebhookInput struct {
	NamespaceID entity.ContainerRegistryNamespaceID
	// Secret is the value of the Authorization header.
	Secret string
	Event  WebhookEvent
}
