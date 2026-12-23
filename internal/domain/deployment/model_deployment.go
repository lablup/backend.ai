package deployment

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// ModelRevisionKind is the field kind of a row of model_revisions. The owner of a row is its
// model deployment.
type ModelRevisionKind struct{}

// FieldType returns "model_revision".
func (ModelRevisionKind) FieldType() entity.Type { return "model_revision" }

// ModelRevisionID identifies a model revision.
type ModelRevisionID = entity.FieldID[ModelRevisionKind]

// ModelDeployment is a model deployment as the layers exchange it. Its id is the one of the
// deployment it owns. CurrentRevisionID is the model revision of the current revision of that
// deployment, nil until the worker has deployed one.
type ModelDeployment struct {
	ID                modeldeployment.ModelDeploymentID
	CurrentRevisionID *ModelRevisionID
	CreatedAt         time.Time
}

// ModelRevision is a model revision as the layers exchange it. DeploymentRevisionID is nil
// after the revision history limit removed the deployment revision made from it.
type ModelRevision struct {
	ID                      ModelRevisionID
	ModelDeploymentID       modeldeployment.ModelDeploymentID
	RevisionNumber          int32
	DeploymentRevisionID    *RevisionID
	ImageID                 *entity.ImageID
	ClusterMode             ClusterMode
	ClusterSize             int32
	ResourceOpts            json.RawMessage
	Slots                   []SlotQuantity
	Environ                 json.RawMessage
	RuntimeVariantID        *entity.RuntimeVariantID
	PresetValues            []PresetValue
	ModelMount              ModelMount
	Mounts                  []RevisionMount
	ModelDefinitionOverride json.RawMessage
	RevisionPresetID        *entity.DeploymentPresetID
	CreatedAt               time.Time
}

// ValidateModel checks the input of the creation of a model deployment: the one of a
// deployment, with a model folder.
func (in CreateInput) ValidateModel() error {
	if err := in.Validate(); err != nil {
		return err
	}
	if in.Revision.ModelMount == nil {
		return invalid(errcode.Create, "modelMountConfig is needed for a model deployment")
	}
	return nil
}

// ValidateModelBulkIDs checks the ids of a partial bulk get of model deployments: at least one
// and at most MaxBulkItems.
func ValidateModelBulkIDs(op errcode.Operation, ids []modeldeployment.ModelDeploymentID) error {
	if len(ids) == 0 || len(ids) > MaxBulkItems {
		return errcode.NewEntity(modeldeployment.Kind{}.Type(), op, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("1 to %d model deployments are named", MaxBulkItems))
	}
	return nil
}

func modelOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: modeldeployment.Kind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// CreateModelOperation is the create of a model deployment in a project.
func CreateModelOperation() rbac.ScopeOp {
	return rbac.ScopeOp{Operation: modelOperation(rbac.PermissionCreate, "create_model_deployment", errcode.Create)}
}

// GetModelOperation is the get of one model deployment.
func GetModelOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: modelOperation(rbac.PermissionRead, "get_model_deployment", errcode.Read)}
}

// BulkGetModelOperation is the partial bulk get of model deployments.
func BulkGetModelOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: modelOperation(rbac.PermissionRead, "partial_bulk_get_model_deployments", errcode.Read)}
}

// SearchModelRevisionsOperation is the search of the model revisions of one model deployment.
func SearchModelRevisionsOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: modelOperation(rbac.PermissionRead, "search_model_revisions", errcode.Search)}
}

// BulkGetModelRevisionOperation is the partial bulk get of model revisions: a READ of the model
// deployment of each row.
func BulkGetModelRevisionOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: modelOperation(rbac.PermissionRead, "partial_bulk_get_model_revisions", errcode.Read)}
}

// ModelNotFound is a model deployment or a model revision that does not exist.
func ModelNotFound(op errcode.Operation) error {
	return errcode.NewEntity(modeldeployment.Kind{}.Type(), op, errcode.NotFound)
}
