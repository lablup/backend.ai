package deployment

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/entity/modeldeployment"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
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
	// DesiredState is the one of the deployment it owns; the API does not show it.
	DesiredState DesiredState
}

// ModelRevision is a model revision as the layers exchange it. DeploymentRevisionID is nil
// after the revision history limit removed the deployment revision made from it.
type ModelRevision struct {
	ID                   ModelRevisionID
	ModelDeploymentID    modeldeployment.ModelDeploymentID
	RevisionNumber       int32
	DeploymentRevisionID *RevisionID
	ImageID              *entity.ImageID
	ClusterMode          ClusterMode
	ClusterSize          int32
	ResourceOpts         json.RawMessage
	Slots                []SlotQuantity
	// CudaDevices is as that of Revision.
	CudaDevices             int32
	Environ                 json.RawMessage
	RuntimeVariantID        *entity.RuntimeVariantID
	PresetValues            []PresetValue
	ModelMount              ModelMount
	Mounts                  []RevisionMount
	ModelDefinitionOverride json.RawMessage
	RevisionPresetID        *entity.DeploymentPresetID
	DeviceModelID           *devicemodelentity.DeviceModelID
	CreatedAt               time.Time
	Recipe                  recipeentity.Source
}

// ValidateModel checks the input of the creation of a model deployment: the one of a
// deployment, with a model folder.
func (in CreateInput) ValidateModel() error {
	// Before Validate, which would ask for the ports of a health check or a metrics endpoint. A
	// request with no model folder is told of the folder below.
	if in.Revision.ModelMount != nil {
		if err := in.Revision.ValidateModelRevision(errcode.Create); err != nil {
			return err
		}
	}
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

// AddModelRevisionInput is the input of a new model revision.
type AddModelRevisionInput struct {
	ModelDeploymentID modeldeployment.ModelDeploymentID
	Revision          RevisionInput
	// Recipe, RecipeDeviceModelID and Started are as those of CreateInput.
	Recipe              *recipeentity.Request
	RecipeDeviceModelID *devicemodelentity.DeviceModelID
	Started             *recipeentity.Start
}

// Validate checks the revision as the one of a deployment, with a model folder.
func (in AddModelRevisionInput) Validate() error {
	// Before Validate, which would ask for the ports of a health check or a metrics endpoint.
	if err := in.Revision.ValidateModelRevision(errcode.Update); err != nil {
		return err
	}
	return in.Revision.Validate(errcode.Update)
}

// Validate checks the revision of the request. An invalid revision with a model folder is told
// what a model revision does not take first. A valid one is left to the write, which answers a
// conflict for a general deployment.
func (in AddRevisionInput) Validate() error {
	err := in.Revision.Validate(errcode.Update)
	if err == nil || in.Revision.ModelMount == nil {
		return err
	}
	if modelErr := in.Revision.ValidateModelRevision(errcode.Update); modelErr != nil {
		return modelErr
	}
	return err
}

// ValidateModelRevision checks what a model revision needs of a revision request: a model
// folder, and none of the values the model definition gives.
func (in RevisionInput) ValidateModelRevision(op errcode.Operation) error {
	if in.ModelMount == nil {
		return invalid(op, "modelMountConfig is needed for a model revision")
	}
	if len(in.Ports) > 0 || in.HealthCheck != nil || in.MetricsEndpoint != nil {
		return invalid(op, "the ports, the health check and the metrics endpoint of a model revision come from its model definition")
	}
	return nil
}

// ActivateModelInput is the input of the activation of a model revision.
type ActivateModelInput struct {
	ModelDeploymentID modeldeployment.ModelDeploymentID
	RevisionID        ModelRevisionID
}

// ModelUpdateInput is the input of the update of a model deployment. A field left out stays.
type ModelUpdateInput struct {
	Name                 patch.Value[string]
	Strategy             patch.Value[string]
	StrategySettings     patch.Value[json.RawMessage]
	RevisionHistoryLimit patch.Value[int32]
	DeployingTimeoutSecs patch.Value[int32]
}

// Deployment is the update of the deployment the model deployment owns.
func (in ModelUpdateInput) Deployment() UpdateInput {
	return UpdateInput{
		Name: in.Name, Strategy: in.Strategy, StrategySettings: in.StrategySettings,
		RevisionHistoryLimit: in.RevisionHistoryLimit, DeployingTimeoutSecs: in.DeployingTimeoutSecs,
	}
}

// Validate checks the input.
func (in ModelUpdateInput) Validate() error { return in.Deployment().Validate() }

// IsEmpty reports whether the input changes nothing.
func (in ModelUpdateInput) IsEmpty() bool { return in.Deployment().IsEmpty() }

// ModelUpdateItem is one model deployment of a partial bulk update.
type ModelUpdateItem struct {
	ID    modeldeployment.ModelDeploymentID
	Input ModelUpdateInput
}

// ItemID returns ID.
func (it ModelUpdateItem) ItemID() modeldeployment.ModelDeploymentID { return it.ID }

// ItemInput returns Input.
func (it ModelUpdateItem) ItemInput() ModelUpdateInput { return it.Input }

// BulkTerminateModelInput is the input of a partial bulk termination of model deployments.
type BulkTerminateModelInput struct {
	IDs   []modeldeployment.ModelDeploymentID
	Force bool
}

// CheckOwnedUpdate refuses an update through the deployment API of a field of an owned
// deployment that the model deployment API changes.
func CheckOwnedUpdate(in UpdateInput) error {
	if in.Name.IsOmitted() && in.Strategy.IsOmitted() && in.StrategySettings.IsOmitted() &&
		in.RevisionHistoryLimit.IsOmitted() && in.DeployingTimeoutSecs.IsOmitted() {
		return nil
	}
	return Conflict(errcode.Update, "the deployment belongs to a model deployment: change its name, strategy, strategy settings, revision history limit and deploying timeout with the model deployment API")
}

// CheckPurgeableModel refuses the purge of a model deployment whose deployment is not
// terminated.
func CheckPurgeableModel(state State) error {
	if state != StateTerminated {
		return errcode.NewEntity(modeldeployment.Kind{}.Type(), errcode.Purge, errcode.Conflict).WithMsg("the deployment is not terminated")
	}
	return nil
}

// UpdateModelOperation is the update of one model deployment.
func UpdateModelOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: modelOperation(rbac.PermissionUpdate, "update_model_deployment", errcode.Update)}
}

// PartialBulkUpdateModelOperation is the partial bulk update of model deployments.
func PartialBulkUpdateModelOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: modelOperation(rbac.PermissionUpdate, "partial_bulk_update_model_deployments", errcode.Update)}
}

// AddModelRevisionOperation is the add of a model revision.
func AddModelRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: modelOperation(rbac.PermissionUpdate, "add_model_revision", errcode.Update)}
}

// ActivateModelRevisionOperation is the activation of a model revision.
func ActivateModelRevisionOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: modelOperation(rbac.PermissionUpdate, "activate_model_revision", errcode.Update)}
}

// TerminateModelOperation is the termination request of one model deployment. A forced one
// needs the permission to hard delete.
func TerminateModelOperation(force bool) rbac.SingleOp {
	if force {
		return rbac.SingleOp{Operation: modelOperation(rbac.PermissionHardDelete, "force_terminate_model_deployment", errcode.Purge)}
	}
	return rbac.SingleOp{Operation: modelOperation(rbac.PermissionSoftDelete, "terminate_model_deployment", errcode.SoftDelete)}
}

// PartialBulkTerminateModelOperation is the partial bulk termination request.
func PartialBulkTerminateModelOperation(force bool) rbac.BulkOp {
	if force {
		return rbac.BulkOp{Operation: modelOperation(rbac.PermissionHardDelete, "partial_bulk_force_terminate_model_deployments", errcode.Purge)}
	}
	return rbac.BulkOp{Operation: modelOperation(rbac.PermissionSoftDelete, "partial_bulk_terminate_model_deployments", errcode.SoftDelete)}
}

// PurgeModelOperation is the purge of one model deployment.
func PurgeModelOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: modelOperation(rbac.PermissionHardDelete, "purge_model_deployment", errcode.Purge)}
}
