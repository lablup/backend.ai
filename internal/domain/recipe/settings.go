package recipe

import (
	"encoding/json/jsontext"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
)

// Kind is the kind of a recipe.
type Kind string

// The kinds.
const (
	KindSession         Kind = "session"
	KindDeployment      Kind = "deployment"
	KindModelDeployment Kind = "model_deployment"
)

// Settings is the settings of a recipe: *SessionSettings, *DeploymentSettings or
// *ModelDeploymentSettings.
type Settings interface {
	normalize(c *checker)
	places() []place
	// resources returns the resource lists written, nil when none is.
	resources() [][]Slot
	clone() Settings
}

// Size is a BinarySizeInput.
type Size struct {
	Expr string `json:"expr"`
}

// Slot is the quantity of a resource slot.
type Slot struct {
	SlotName string `json:"slotName"`
	Quantity string `json:"quantity"`
}

// Environ is an environment variable.
type Environ struct {
	Key   string  `json:"key"`
	Value *string `json:"value,omitzero"`
}

// Mount is where and how a folder is mounted. A recipe keeps no folder: VFolderID is set only
// in a request of Merge and in its result.
type Mount struct {
	VFolderID        *Reference `json:"vfolderId,omitzero" recipe:"request"`
	Subpath          *string    `json:"subpath,omitzero"`
	MountDestination *string    `json:"mountDestination,omitzero"`
	MountPermission  *string    `json:"mountPermission,omitzero"`
}

// GroupValues is what a kernel group and the top level of a session create both take.
type GroupValues struct {
	ImageID         *Reference `json:"imageId,omitzero"`
	DeviceModelID   *Reference `json:"deviceModelId,omitzero" recipe:"request"`
	Resources       []Slot     `json:"resources,omitzero"`
	Shmem           *Size      `json:"shmem,omitzero"`
	Environ         []Environ  `json:"environ,omitzero"`
	Mounts          []Mount    `json:"mounts,omitzero"`
	PreopenPorts    []int32    `json:"preopenPorts,omitzero"`
	BootstrapScript *string    `json:"bootstrapScript,omitzero"`
}

// KernelGroup is the settings of one role.
type KernelGroup struct {
	Role         string `json:"role"`
	ReplicaCount *int32 `json:"replicaCount,omitzero"`
	GroupValues
}

// Delimiter is a pair of delimiters of the service argument interpolation.
type Delimiter struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Interpolation is the service argument interpolation.
type Interpolation struct {
	Delimiters []Delimiter `json:"delimiters,omitzero"`
}

// Batch is the batch setting of a batch session.
type Batch struct {
	StartupCommand *string `json:"startupCommand,omitzero"`
	TimeoutSec     *int32  `json:"timeoutSec,omitzero"`
}

// SessionSettings is a part of CreateSessionInput.
type SessionSettings struct {
	SessionType *string `json:"sessionType,omitzero"`
	GroupValues
	ClusterSize          *int32         `json:"clusterSize,omitzero"`
	KernelGroups         []KernelGroup  `json:"kernelGroups,omitzero"`
	ClusterMode          *string        `json:"clusterMode,omitzero"`
	Tier                 *int32         `json:"tier,omitzero"`
	Priority             *int32         `json:"priority,omitzero"`
	IsPreemptible        *bool          `json:"isPreemptible,omitzero"`
	AgentSelectionPolicy *string        `json:"agentSelectionPolicy,omitzero"`
	Interpolation        *Interpolation `json:"interpolation,omitzero"`
	Tag                  *string        `json:"tag,omitzero"`
	Batch                *Batch         `json:"batch,omitzero"`
	// IngressFrontends is nil when not written and empty for no address.
	IngressFrontends []SessionIngressFrontend `json:"ingressFrontends,omitzero"`
}

// SessionIngressFrontend is a part of SessionIngressFrontendInput: a recipe is used many times, so
// it takes the group of an app alone.
type SessionIngressFrontend struct {
	AppName               string     `json:"appName"`
	IngressGatewayGroupID *Reference `json:"ingressGatewayGroupId,omitzero"`
}

// SessionFrontend is an item of the list of a session whose group is there.
type SessionFrontend struct {
	AppName string
	GroupID ingressgatewaygroupentity.IngressGatewayGroupID
}

// Frontends is the list as a session takes it, nil when not written. An item whose group was
// deleted is left out: its deleted reference excludes the settings.
func (s *SessionSettings) Frontends() []SessionFrontend {
	if s.IngressFrontends == nil {
		return nil
	}
	out := []SessionFrontend{}
	for _, f := range s.IngressFrontends {
		if f.IngressGatewayGroupID == nil {
			continue
		}
		if id, ok := f.IngressGatewayGroupID.ID(); ok {
			out = append(out, SessionFrontend{AppName: f.AppName, GroupID: entity.NewID[ingressgatewaygroupentity.Kind](id)})
		}
	}
	return out
}

// DeploymentValues is what both deployment creates take beside the first revision.
type DeploymentValues struct {
	Tags []string `json:"tags,omitzero"`
	// IngressFrontends is nil when not written and empty for no address.
	IngressFrontends     []IngressFrontend `json:"ingressFrontends,omitzero"`
	ReplicaCount         *int32            `json:"replicaCount,omitzero"`
	Strategy             *string           `json:"strategy,omitzero"`
	StrategySettings     jsontext.Value    `json:"strategySettings,omitzero"`
	RevisionHistoryLimit *int32            `json:"revisionHistoryLimit,omitzero"`
}

// IngressFrontend is a part of DeploymentIngressFrontendInput: a recipe is used many times, so it
// takes no name and no port of the address.
type IngressFrontend struct {
	// TargetPort is the port of the deployment; nil is the first port of each revision.
	TargetPort            *int32     `json:"targetPort,omitzero"`
	IngressGatewayGroupID *Reference `json:"ingressGatewayGroupId,omitzero"`
}

// Frontend is an item of the list whose group is there.
type Frontend struct {
	TargetPort *int32
	GroupID    ingressgatewaygroupentity.IngressGatewayGroupID
}

// Frontends is the list as a deployment takes it, nil when not written. An item whose group was
// deleted is left out: its deleted reference excludes the settings.
func (v DeploymentValues) Frontends() []Frontend {
	if v.IngressFrontends == nil {
		return nil
	}
	out := []Frontend{}
	for _, f := range v.IngressFrontends {
		if f.IngressGatewayGroupID == nil {
			continue
		}
		if id, ok := f.IngressGatewayGroupID.ID(); ok {
			out = append(out, Frontend{TargetPort: f.TargetPort, GroupID: entity.NewID[ingressgatewaygroupentity.Kind](id)})
		}
	}
	return out
}

// RevisionValues is what both first revisions take.
type RevisionValues struct {
	ImageID       *Reference     `json:"imageId,omitzero"`
	DeviceModelID *Reference     `json:"deviceModelId,omitzero" recipe:"request"`
	ClusterMode   *string        `json:"clusterMode,omitzero"`
	ClusterSize   *int32         `json:"clusterSize,omitzero"`
	ResourceSlots []Slot         `json:"resourceSlots,omitzero"`
	ResourceOpts  jsontext.Value `json:"resourceOpts,omitzero"`
	Environ       jsontext.Value `json:"environ,omitzero"`
	Mounts        []Mount        `json:"mounts,omitzero"`
}

// Port is a port of a deployment revision.
type Port struct {
	Port     int32  `json:"port"`
	Protocol string `json:"protocol"`
}

// HealthCheck is the health check of a deployment revision.
type HealthCheck struct {
	Port               *int32   `json:"port,omitzero"`
	Path               *string  `json:"path,omitzero"`
	Interval           *float64 `json:"interval,omitzero"`
	MaxRetries         *int32   `json:"maxRetries,omitzero"`
	InitialDelay       *float64 `json:"initialDelay,omitzero"`
	MaxWaitTime        *float64 `json:"maxWaitTime,omitzero"`
	ExpectedStatusCode *int32   `json:"expectedStatusCode,omitzero"`
}

// MetricsEndpoint is where a deployment revision serves its metrics.
type MetricsEndpoint struct {
	Port *int32  `json:"port,omitzero"`
	Path *string `json:"path,omitzero"`
}

// DeploymentRevision is a part of InitialDeploymentRevisionInput.
type DeploymentRevision struct {
	RevisionValues
	Ports                  []Port           `json:"ports,omitzero"`
	HealthCheck            *HealthCheck     `json:"healthCheck,omitzero"`
	MetricsEndpoint        *MetricsEndpoint `json:"metricsEndpoint,omitzero"`
	StartupCommand         *string          `json:"startupCommand,omitzero"`
	BootstrapScript        *string          `json:"bootstrapScript,omitzero"`
	TerminationGracePeriod *float64         `json:"terminationGracePeriod,omitzero"`
}

// DeploymentSettings is a part of CreateDeploymentInput.
type DeploymentSettings struct {
	DeploymentValues
	InitialRevision *DeploymentRevision `json:"initialRevision,omitzero"`
}

// PresetValue is the value of a runtime variant preset.
type PresetValue struct {
	RuntimeVariantPresetID *Reference `json:"runtimeVariantPresetId,omitzero"`
	Value                  *string    `json:"value,omitzero"`
}

// ModelMount is a part of ModelMountConfigInput. VFolderID is as in Mount.
type ModelMount struct {
	VFolderID        *Reference `json:"vfolderId,omitzero" recipe:"request"`
	MountDestination *string    `json:"mountDestination,omitzero"`
	Subpath          *string    `json:"subpath,omitzero"`
	Permission       *string    `json:"permission,omitzero"`
	DefinitionPath   *string    `json:"definitionPath,omitzero"`
}

// ModelRevision is a part of InitialModelRevisionInput.
type ModelRevision struct {
	RuntimeVariantID *Reference `json:"runtimeVariantId,omitzero"`
	RevisionValues
	PresetValues     []PresetValue  `json:"presetValues,omitzero"`
	ModelMountConfig *ModelMount    `json:"modelMountConfig,omitzero"`
	ModelDefinition  jsontext.Value `json:"modelDefinition,omitzero"`
}

// ModelDeploymentSettings is a part of CreateModelDeploymentInput.
type ModelDeploymentSettings struct {
	DeploymentValues
	InitialRevision *ModelRevision `json:"initialRevision,omitzero"`
}
