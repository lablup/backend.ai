package entityext

import (
	"encoding/json"
	"fmt"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const maxNameLength = 64

// Kind names the entity kind whose rows select an entity extension (`container_registry`).
// Each entity package declares its value, and `entity_extensions` stores it.
type Kind string

// Name is the name of an entity extension, the value of the name column of a row (`docker`).
type Name string

// ParseName checks a name: 1 to 64 characters, a lower case letter first, then lower case
// letters, digits, `-` and `_`.
func ParseName(s string) (Name, error) {
	if !validWord(s) {
		return "", invalid(errcode.Create, fmt.Sprintf("%q is not an entity extension name: use 1 to %d lower case letters, digits, '-' and '_', a letter first", s, maxNameLength))
	}
	return Name(s), nil
}

func validWord(s string) bool {
	if s == "" || len(s) > maxNameLength || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := range len(s) {
		c := s[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' && c != '_' {
			return false
		}
	}
	return true
}

// Source is where an entity extension comes from.
type Source string

// SourceBuiltin is an entity extension of the server binary. It is the only source now.
const SourceBuiltin Source = "builtin"

// Disableability says whether an operator may disable an entity extension.
type Disableability int

// The values of Disableability. The zero value is CanDisable: only an entity extension that
// cannot be disabled is marked.
const (
	CanDisable Disableability = iota
	CannotDisable
)

// State is the enabled state an operator set for one entity extension of a kind: a row of
// `entity_extensions`.
type State struct {
	Name    Name
	Enabled bool
}

// Extension is one entity extension of an entity kind. S is the spec type of the kind: the
// data the entity package reads to run the extension.
type Extension[S any] struct {
	Name Name
	// Source is set by Registry.Register.
	Source Source
	// Settings is the shape of `settings`. Required.
	Settings Shape
	// Secret is the shape of `secret`. Nil for an entity extension that takes no secret.
	Secret Shape
	// QueryKeys are the `settings` keys that accept an equality condition.
	QueryKeys []QueryKey
	// Spec is what the entity kind defines: data, not methods.
	Spec S
	// Disableable is CannotDisable for an entity extension an operator may not disable.
	Disableable Disableability
}

// Description is what the entity API shows of an entity extension.
type Description struct {
	Name           Name            `json:"name"`
	Source         Source          `json:"source"`
	Enabled        bool            `json:"enabled"`
	Disableable    bool            `json:"disableable"`
	SettingsSchema json.RawMessage `json:"settings_schema"`
	SecretSchema   json.RawMessage `json:"secret_schema,omitempty"`
	SecretFields   []string        `json:"secret_fields"`
	QueryKeys      []QueryKey      `json:"query_keys"`
}
