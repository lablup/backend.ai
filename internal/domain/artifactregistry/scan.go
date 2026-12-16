package artifactregistry

import (
	"fmt"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// ScanState is the state of a scan.
type ScanState string

// The states of a scan.
const (
	ScanPending   ScanState = "pending"
	ScanRunning   ScanState = "running"
	ScanSucceeded ScanState = "succeeded"
	ScanFailed    ScanState = "failed"
)

// ScanDesiredState is the request the worker handles. ScanNoRequest is the NULL of the column.
type ScanDesiredState string

// The desired states of a scan.
const (
	ScanNoRequest        ScanDesiredState = ""
	ScanDesiredSucceeded ScanDesiredState = "succeeded"
)

// The artifact types a scan reads and the keys it sorts by.
const (
	ArtifactModel   = "model"
	ArtifactPackage = "package"
	ArtifactImage   = "image"

	SortDownloads = "downloads"
	SortLikes     = "likes"
	SortCreated   = "created"
	SortModified  = "modified"
)

// MaxScanModels is the number of models a scan names at most.
const MaxScanModels = 100

// ScanModel is a model a scan names.
type ScanModel struct {
	ModelID  string  `json:"model_id"`
	Revision *string `json:"revision,omitempty"`
}

// ScanOptions are the options of a scan request, as `artifact_registry_scans.options` holds
// them.
type ScanOptions struct {
	ArtifactType *string     `json:"artifact_type,omitempty"`
	Limit        *int        `json:"limit,omitempty"`
	SortKey      *string     `json:"sort_key,omitempty"`
	Search       *string     `json:"search,omitempty"`
	Models       []ScanModel `json:"models,omitempty"`
}

// Scan is a scan request of an artifact registry.
type Scan struct {
	ID           entity.ArtifactRegistryScanID
	RegistryID   entity.ArtifactRegistryID
	Options      ScanOptions
	DesiredState ScanDesiredState
	State        ScanState
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Target is the runtime id of the scan, the target of its history rows.
func (s Scan) Target() entity.RuntimeID {
	return entity.RuntimeID{Type: s.ID.FieldType(), UUID: s.ID.UUID()}
}

// ScanType is the entity type of a scan.
func ScanType() entity.Type { return entity.ArtifactRegistryScanKind{}.FieldType() }

// ScanInput is the input of a scan request.
type ScanInput struct {
	RegistryID entity.ArtifactRegistryID
	Options    ScanOptions
}

// Validate checks the options: a limit of at least 1, the known artifact type and sort key,
// and a search or models, not both; models are 1 to MaxScanModels and each has an id.
func (in ScanInput) Validate() error {
	o := in.Options
	if o.Limit != nil && *o.Limit < 1 {
		return invalid(errcode.Update, "limit must be at least 1")
	}
	if o.ArtifactType != nil && !slices.Contains([]string{ArtifactModel, ArtifactPackage, ArtifactImage}, *o.ArtifactType) {
		return invalid(errcode.Update, fmt.Sprintf("%q is not an artifact type", *o.ArtifactType))
	}
	if o.SortKey != nil && !slices.Contains([]string{SortDownloads, SortLikes, SortCreated, SortModified}, *o.SortKey) {
		return invalid(errcode.Update, fmt.Sprintf("%q is not a sort key", *o.SortKey))
	}
	if o.Search != nil && o.Models != nil {
		return invalid(errcode.Update, "give search or models, not both")
	}
	if o.Models != nil {
		if len(o.Models) < 1 || len(o.Models) > MaxScanModels {
			return invalid(errcode.Update, fmt.Sprintf("models must have 1 to %d items", MaxScanModels))
		}
		for _, m := range o.Models {
			if m.ModelID == "" {
				return invalid(errcode.Update, "the id of a model must not be empty")
			}
		}
		if o.Limit != nil {
			return invalid(errcode.Update, "limit cannot be given with models")
		}
	}
	return nil
}

// ScanFilter is the filter of the scans of a registry.
type ScanFilter struct {
	State     *query.EnumFilter[ScanState]
	CreatedAt *query.TimeFilter
}

// ScanListInput is the input of the list of the scans under several registries.
type ScanListInput struct {
	Registries []entity.ArtifactRegistryID
	Filter     ScanFilter
	Page       query.Page
	Skip       query.Skip
}

// ScanList is the page of the scans of one registry.
type ScanList struct {
	RegistryID entity.ArtifactRegistryID
	Page       query.Result[Scan]
}

// ScanConflict is the conflict of a scan request on a registry whose entity extension is
// disabled or that has a scan that has not finished.
func ScanConflict(msg string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg(msg)
}
