package executionenvironment

import (
	"encoding/json"
	"log/slog"
)

// Registration is an execution environment as the worker reads it to build its runtime: the row,
// the name of its resource group and the material of its credential. It is read only in the
// worker and never leaves it.
type Registration struct {
	ExecutionEnvironment
	// ResourceGroupName is the name of the resource group the agents of its nodes join.
	ResourceGroupName string
	// Credential is the material of the credential the row names, nil when it names none.
	Credential *CredentialMaterial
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
