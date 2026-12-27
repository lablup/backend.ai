package recipe

import (
	"encoding/json/v2"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// MaxBulkItems is the number of recipes a bulk read takes at most.
const MaxBulkItems = 100

// Type is the entity type of a recipe.
func Type() entity.Type { return recipeentity.Kind{}.Type() }

// ScopeType is the scope a recipe belongs to.
type ScopeType string

// The scopes.
const (
	ScopePublic  ScopeType = "public"
	ScopeProject ScopeType = "project"
	ScopeUser    ScopeType = "user"
)

// SupportStatus is the status of a device support.
type SupportStatus string

// The statuses.
const (
	StatusUnverified  SupportStatus = "unverified"
	StatusVerified    SupportStatus = "verified"
	StatusUnsupported SupportStatus = "unsupported"
)

// Recipe is a recipe with its current revision.
type Recipe struct {
	ID          recipeentity.RecipeID
	Name        string
	Description *string
	Kind        Kind
	ScopeType   ScopeType
	// ProjectID is set for a project recipe, UserID for a user recipe.
	ProjectID *entity.ProjectID
	UserID    *entity.UserID
	// CreatorID is nil once the user that made the recipe is purged.
	CreatorID *entity.UserID
	State     lifecycle.State
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
	Revision  SavedRevision
}

// SavedRevision is a stored revision of a recipe. A reference to a deleted entity is a
// DeletedReference, and a vfolder input whose folder was deleted has no default.
type SavedRevision struct {
	ID        recipeentity.RevisionID
	Number    int32
	CreatedAt time.Time
	Common    Settings
	Inputs    []Input
	// Configurations are in their order. A named condition whose device models were all
	// deleted names none.
	Configurations []SavedConfiguration
	// Supports are the device supports of the configurations and the unsupported devices.
	Supports []DeviceSupport
}

// RevisionOf is a revision of a recipe, current or not, with its recipe.
type RevisionOf struct {
	Recipe   Recipe
	Revision SavedRevision
}

// SavedConfiguration is a stored run configuration.
type SavedConfiguration struct {
	ID recipeentity.ConfigurationID
	Configuration
}

// DeviceSupport is the status of a device model in a revision. ConfigurationID is nil for an
// unsupported device, and DeviceModelID is nil for a CPU configuration.
type DeviceSupport struct {
	ID              recipeentity.DeviceSupportID
	ConfigurationID *recipeentity.ConfigurationID
	DeviceModelID   *devicemodelentity.DeviceModelID
	Status          SupportStatus
	Reason          *string
	VerifiedBy      *entity.UserID
	VerifiedAt      *time.Time
}

// CreateInput is the input of a create: the recipe and its first revision. ProjectID is the
// project of a project recipe. UserID is the user of a user recipe, the acting user when nil.
type CreateInput struct {
	Name        string
	Description *string
	Kind        Kind
	ScopeType   ScopeType
	ProjectID   *entity.ProjectID
	UserID      *entity.UserID

	Common         Settings
	Inputs         []Input
	Configurations []Configuration
	Unsupported    []UnsupportedDevice
}

// Check checks what the input alone shows and writes each value of the revision in one form,
// in place. The entities it refers to are checked by the store.
func (in *CreateInput) Check() error {
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > maxNameLength {
		return invalid(fmt.Sprintf("name has %d characters, outside 1 to %d", n, maxNameLength))
	}
	scoped := false
	switch in.ScopeType {
	case ScopePublic:
		scoped = in.ProjectID == nil && in.UserID == nil
	case ScopeProject:
		scoped = in.ProjectID != nil && in.UserID == nil
	case ScopeUser:
		scoped = in.ProjectID == nil
	}
	if !scoped {
		return invalid("the scope is public, a project or a user")
	}
	var want Settings
	switch in.Kind {
	case KindSession:
		want = &SessionSettings{}
	case KindDeployment:
		want = &DeploymentSettings{}
	case KindModelDeployment:
		want = &ModelDeploymentSettings{}
	default:
		return invalid(fmt.Sprintf("%q is not a recipe kind", string(in.Kind)))
	}
	if in.Common != nil && !sameKind(in.Common, want) {
		return invalid("common: the settings are of another kind of recipe")
	}
	revision := Revision{
		Public: in.ScopeType == ScopePublic, Common: in.Common, Inputs: in.Inputs,
		Configurations: in.Configurations, Unsupported: in.Unsupported,
	}
	return revision.Check()
}

// UnmarshalStored reads the settings Marshal wrote. It checks no rule, so that a revision
// saved earlier stays readable.
func UnmarshalStored(kind Kind, raw []byte) (Settings, error) {
	var s Settings
	switch kind {
	case KindSession:
		s = &SessionSettings{}
	case KindDeployment:
		s = &DeploymentSettings{}
	case KindModelDeployment:
		s = &ModelDeploymentSettings{}
	default:
		return nil, fmt.Errorf("%q is not a recipe kind", string(kind))
	}
	if err := json.Unmarshal(raw, s); err != nil {
		return nil, fmt.Errorf("read recipe settings: %w", err)
	}
	return s, nil
}

// ValidateBulkIDs checks the ids of a bulk read: at least one, at most MaxBulkItems, and each
// recipe once.
func ValidateBulkIDs(op errcode.Operation, ids []recipeentity.RecipeID) error {
	fail := func(msg string) error { return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg) }
	if len(ids) == 0 || len(ids) > MaxBulkItems {
		return fail(fmt.Sprintf("a request names 1 to %d recipes", MaxBulkItems))
	}
	seen := make(map[recipeentity.RecipeID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return fail(fmt.Sprintf("recipe %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}
