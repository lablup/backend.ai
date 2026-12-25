package executionenvironment

import (
	"encoding/json"
	"log/slog"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// Registration is an execution environment as the worker reads it to build its runtime: the row
// and the material of its credential. It is read only in the
// worker and never leaves it.
type Registration struct {
	ExecutionEnvironment
	// NodeLabelKey is the label whose values resource groups select nodes by, nil for a kind
	// without node labels.
	NodeLabelKey *string
	// ClusterGroupID is the resource group of an environment without a node label key, nil when
	// none belongs to it or the environment has a key.
	ClusterGroupID *entity.ResourceGroupID
	// Credential is the material of the credential the row names, nil when it names none or the
	// credential is not ready. The registry drops it once the runtime is built.
	Credential *CredentialMaterial
	// CredentialUpdatedAt is the time the credential was last changed, zero for none. A change
	// of the credential builds the runtime again.
	CredentialUpdatedAt time.Time
	// Unavailable is why the row could not be loaded (its credential did not decrypt), empty when
	// it was. The registry keeps the runtime it has built from an earlier load and builds no new
	// one.
	Unavailable string
}

// CredentialMaterial is the kind, the settings and the decrypted secret of a credential. A
// value that is logged or printed hides the secret.
type CredentialMaterial struct {
	Kind     string
	Settings json.RawMessage
	Secret   json.RawMessage
}

// LogValue hides the secret.
func (c CredentialMaterial) LogValue() slog.Value {
	return slog.GroupValue(slog.String("kind", c.Kind), slog.String("secret", "[hidden]"))
}

// String hides the secret.
func (c CredentialMaterial) String() string { return "credential(" + c.Kind + ", secret hidden)" }

// GoString hides the secret.
func (c CredentialMaterial) GoString() string { return c.String() }
