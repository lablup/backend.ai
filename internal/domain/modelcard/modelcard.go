package modelcard

import (
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// AccessLevel is the access level of a model card, as the database stores it. It is stored
// only; no operation reads it to decide access.
type AccessLevel string

// The access levels.
const (
	AccessPublic   AccessLevel = "public"
	AccessInternal AccessLevel = "internal"
)

// Requirement is the least quantity of one resource slot a model card needs. MinQuantity is a
// decimal in the text form of PostgreSQL numeric.
type Requirement struct {
	SlotName    string
	MinQuantity string
}

// ModelCard is a model card as the layers exchange it.
type ModelCard struct {
	ID        entity.ModelCardID
	Name      string
	ProjectID entity.ProjectID
	VFolderID entity.VFolderID
	// CreatorID is nil when the user was removed.
	CreatorID    *entity.UserID
	Author       *string
	Title        *string
	ModelVersion *string
	Description  *string
	Task         *string
	Category     *string
	Architecture *string
	License      *string
	Framework    []string
	Label        []string
	Readme       *string
	AccessLevel  AccessLevel
	// Requirements are the least quantities, ordered by slot name.
	Requirements []Requirement
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Type is the entity type of a model card.
func Type() entity.Type { return entity.ModelCardKind{}.Type() }
