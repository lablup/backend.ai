package credential

import (
	"encoding/json"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The sizes of the columns and of a secret.
const (
	MaxNameLength = 255
	MaxTypeLength = 64
	// MaxSecretSize is the size limit of a secret in bytes.
	MaxSecretSize = 8192
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

const (
	opCreate = errcode.Create
	opUpdate = errcode.Update
)

// Credential is a credential: the login of a container registry server. It never holds the
// secret, only the names of its fields.
type Credential struct {
	ID       entity.CredentialID
	Name     string
	Type     string
	Settings entityext.Settings
	// SecretFields are the names of the secret fields that have a stored value, in the
	// declaration order of the kind.
	SecretFields []string
	// RegistryID is the server the credential serves, nil while it serves none.
	RegistryID *entity.ContainerRegistryID
	// State is ready, or purging which the worker sets.
	State lifecycle.State
	// DesiredState is the purge request, lifecycle.NoRequest while there is none.
	DesiredState lifecycle.DesiredState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a credential.
func Type() entity.Type { return entity.CredentialKind{}.Type() }

// ScopeKind is the kind of the owner of a credential.
type ScopeKind int

// The owners of a credential.
const (
	ScopeDomain ScopeKind = iota
	ScopeProject
	ScopeUser
)

// Scope is a domain, a project or a user. Make it with DomainScope, ProjectScope or UserScope.
type Scope struct {
	Kind ScopeKind
	id   entity.RuntimeID
}

// Runtime returns the scope as an entity id.
func (s Scope) Runtime() entity.RuntimeID { return s.id }

// DomainScope is the scope of a domain.
func DomainScope(id entity.DomainID) Scope { return Scope{Kind: ScopeDomain, id: id.Runtime()} }

// ProjectScope is the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{Kind: ScopeProject, id: id.Runtime()} }

// UserScope is the scope of a user.
func UserScope(id entity.UserID) Scope { return Scope{Kind: ScopeUser, id: id.Runtime()} }

// CreateInput is the input of a create. A nil Scope makes a credential of the global scope.
type CreateInput struct {
	Name     string
	Type     string
	Settings json.RawMessage
	Secret   json.RawMessage
	Scope    *Scope
}

// Validate checks the input against the kind: the lengths, the shape of the settings and of
// the secret. It returns the kind.
func (in CreateInput) Validate() (Kind, error) {
	if err := checkLength(opCreate, "name", in.Name, MaxNameLength); err != nil {
		return Kind{}, err
	}
	if err := checkLength(opCreate, "type", in.Type, MaxTypeLength); err != nil {
		return Kind{}, err
	}
	kind, ok, err := KindOf(in.Type)
	if err != nil {
		return Kind{}, err
	}
	if !ok {
		return Kind{}, invalid(opCreate, fmt.Sprintf("%q is not a credential kind", in.Type))
	}
	if _, err := kind.CheckSettings(opCreate, in.Settings); err != nil {
		return Kind{}, err
	}
	if len(in.Secret) > MaxSecretSize {
		return Kind{}, invalid(opCreate, fmt.Sprintf("secret has %d bytes, over the limit %d", len(in.Secret), MaxSecretSize))
	}
	if err := kind.Secret.Validate(in.Secret); err != nil {
		return Kind{}, fieldError(opCreate, "secret", err)
	}
	return kind, nil
}

// CheckSettings checks the settings against the shape of the kind and returns them. No
// settings is `{}`.
func (k Kind) CheckSettings(op errcode.Operation, raw json.RawMessage) (entityext.Settings, error) {
	if len(raw) == 0 {
		raw = json.RawMessage(`{}`)
	}
	s, err := entityext.NewSettings(raw)
	if err != nil {
		return entityext.Settings{}, fieldError(op, "settings", err)
	}
	if err := k.Settings.Validate(s.JSON()); err != nil {
		return entityext.Settings{}, fieldError(op, "settings", err)
	}
	return s, nil
}

// UpdateInput is the input of an update. A field left out stays. The kind does not change.
type UpdateInput struct {
	Name     patch.Value[string]
	Settings patch.Value[json.RawMessage]
	// Secret is a JSON object of the secret fields to change; nil leaves the secret as it is.
	Secret json.RawMessage
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Settings.IsOmitted() && in.Secret == nil
}

// Validate checks the fields that do not depend on the kind. No field is cleared as a whole.
func (in UpdateInput) Validate() error {
	if in.Name.IsNull() || in.Settings.IsNull() {
		return invalid(opUpdate, "a field of a credential cannot be null")
	}
	if len(in.Secret) > MaxSecretSize {
		return invalid(opUpdate, fmt.Sprintf("secret has %d bytes, over the limit %d", len(in.Secret), MaxSecretSize))
	}
	if v, ok := in.Name.Get(); ok {
		return checkLength(opUpdate, "name", v, MaxNameLength)
	}
	return nil
}

// UpdateItem is the id and the input of an update, as a standard operation takes it.
type UpdateItem struct {
	ID    entity.CredentialID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.CredentialID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// Conflicts are the conflicts a request on a credential whose purge is requested answers.
func Conflicts() lifecycle.Conflicts { return lifecycle.New(Type()) }

// CheckUpdatable returns a conflict for a credential whose purge is requested or under way.
func CheckUpdatable(state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return Conflicts().Update()
	}
	return nil
}

// OwnerNotReady is the conflict of a create whose owner is not ready.
func OwnerNotReady() error {
	return errcode.NewEntity(Type(), opCreate, errcode.Conflict).WithMsg("the owner of the credential is not ready")
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, each credential once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.CredentialID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no credential is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d credentials are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.CredentialID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("credential %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// ScopedIDs returns the uuids of the scopes.
func ScopedIDs(scopes []Scope) []uuid.UUID {
	out := make([]uuid.UUID, len(scopes))
	for i, s := range scopes {
		out[i] = s.id.UUID
	}
	return out
}

func checkLength(op errcode.Operation, field, v string, limit int) error {
	if n := utf8.RuneCountInString(v); n < 1 || n > limit {
		return invalid(op, fmt.Sprintf("%s has %d characters, not between 1 and %d", field, n, limit))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// fieldError is invalid input at the path of the field, with the paths of the cause.
func fieldError(op errcode.Operation, field string, cause error) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(field + ": " + cause.Error()).Wrap(cause)
}
