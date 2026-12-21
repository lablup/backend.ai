package artifactregistry

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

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
	// ArtifactRevisionID is the revision a scan that imports a model settled on. nil until then.
	ArtifactRevisionID *entity.ArtifactRevisionID
	CreatedAt          time.Time
	UpdatedAt          time.Time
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
	// Import, CredentialID and TargetVFolderID are set by ImportModelInput.Scan: the scan reads
	// with the credential and starts the import of the revision it finds.
	Import          bool
	CredentialID    *entity.CredentialID
	TargetVFolderID *entity.VFolderID
}

// ImportModelInput is the input of the import of one model: a scan of the model that starts
// the import of its revision. A credential left out is the credential of the registry, and a
// vfolder left out is the default artifact storage, which every reader of the artifact shares.
type ImportModelInput struct {
	RegistryID      entity.ArtifactRegistryID
	ModelID         string
	Revision        *string
	CredentialID    *entity.CredentialID
	TargetVFolderID *entity.VFolderID
}

// Scan is the scan request of the input: the model alone, with the import.
func (in ImportModelInput) Scan() ScanInput {
	typ := ArtifactModel
	return ScanInput{
		RegistryID: in.RegistryID,
		Options: ScanOptions{
			ArtifactType: &typ,
			Models:       []ScanModel{{ModelID: in.ModelID, Revision: in.Revision}},
		},
		Import: true, CredentialID: in.CredentialID, TargetVFolderID: in.TargetVFolderID,
	}
}

// Validate checks the options: a limit of at least 1, the known artifact type and sort key,
// and a search or models, not both; models are 1 to MaxScanModels and each has an id.
func (in ScanInput) Validate() error {
	o := in.Options
	if !in.Import && (in.CredentialID != nil || in.TargetVFolderID != nil) {
		return invalid(errcode.Update, "a credential or a vfolder is given for a scan that does not import")
	}
	if in.Import {
		if len(o.Models) != 1 {
			return invalid(errcode.Update, "an import names one model")
		}
		if r := o.Models[0].Revision; r != nil && *r == "" {
			return invalid(errcode.Update, "the revision of a model must not be empty")
		}
	}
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

// AppliedRevision is a revision a report names that is in the table after the scan applied it.
type AppliedRevision struct {
	ID       uuid.UUID
	Artifact string
	Version  string
}

// PickModelRevision is the revision of the model a scan imports among the revisions of its
// report: of the artifact named by the model id (the case does not matter) and, when the model
// names a revision, of that version, else the only one. A revision the report names twice
// counts once. Anything else fails the scan.
func PickModelRevision(m ScanModel, found []AppliedRevision) (AppliedRevision, error) {
	var picked []AppliedRevision
	for _, r := range found {
		if !strings.EqualFold(r.Artifact, m.ModelID) || (m.Revision != nil && r.Version != *m.Revision) {
			continue
		}
		if !slices.ContainsFunc(picked, func(p AppliedRevision) bool { return p.ID == r.ID }) {
			picked = append(picked, r)
		}
	}
	if len(picked) != 1 {
		return AppliedRevision{}, fmt.Errorf("the report has %d revisions of the model %s to import, want one", len(picked), m.ModelID)
	}
	return picked[0], nil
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

// ModelImportConflict is the conflict of an import of a model that has an import of the same
// model that has not finished. Its code, `artifact-registry-scan_create_conflict`, differs from
// the code of ScanConflict, so a client tells "this model is being imported" from the others.
func ModelImportConflict(model string) error {
	return errcode.NewEntity(ScanType(), errcode.Create, errcode.Conflict).WithMsg("the model " + model + " has an import that has not finished")
}

// ScanConflict is the conflict of a scan request on a registry whose entity extension is
// disabled or that has a scan that has not finished.
func ScanConflict(msg string) error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg(msg)
}
