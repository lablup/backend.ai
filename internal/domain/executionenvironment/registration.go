package executionenvironment

import (
	"encoding/json"
	"log/slog"
	"time"
)

// Registration is an execution environment as the worker reads it to build its runtime: the row
// and the material of its credential. It is read only in the
// worker and never leaves it.
type Registration struct {
	ExecutionEnvironment
	// ResourceGroupName is the name of the resource group the row names, which the agents of
	// the nodes first register in.
	ResourceGroupName string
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
