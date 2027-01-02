package deployment

import (
	"encoding/json"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
)

// DeploymentGroupSpecVersion is the format of DeploymentGroupSpec the store writes.
const DeploymentGroupSpecVersion = 2

// DeploymentGroupSpec is what the `spec` column of a component holds, as JSON: the settled
// values of the rows the creation of its kind writes, after the revision preset, the model
// definition and the defaults filled what the request left out. The worker writes the rows
// from it and resolves nothing again. The id of the deployment is the `deployment_id` of the
// component. Renaming a field of this type or of a type it holds changes the stored format.
type DeploymentGroupSpec struct {
	Version    int
	Deployment DeploymentGroupDeploymentSpec
	// Revision is the first revision of the deployment, the target revision.
	Revision DeploymentGroupRevisionSpec
	// ModelRevision is the first model revision of a model deployment; nil for a deployment.
	// It has no ports, health check, metrics endpoint, command or callback.
	ModelRevision *DeploymentGroupRevisionSpec `json:",omitempty"`
}

// DeploymentGroupDeploymentSpec is the deployment row and the agents it links.
type DeploymentGroupDeploymentSpec struct {
	Name            string
	DomainID        entity.DomainID
	ProjectID       entity.ProjectID
	ResourceGroupID entity.ResourceGroupID
	CreatorID       *entity.UserID
	OwnerID         entity.UserID
	Tags            []string
	ReplicaCount    int32
	// Frontends are the ingress frontends of the deployment. Nil, not specified, is one in the
	// default authenticated group on the first port when that port is HTTP; empty is none.
	Frontends            []ComponentFrontend
	Strategy             string
	StrategySettings     json.RawMessage
	RevisionHistoryLimit int32
	ManagedBy            *Manager
	AgentIDs             []entity.AgentID
}

// ComponentFrontend is an ingress frontend the deployment of a component is made with. A
// component is made more than once, so it holds no name and no port of the address: they are
// those of a frontend that asks for none.
type ComponentFrontend struct {
	// TargetPort is the port of the deployment; nil is the first port of each revision.
	TargetPort *int32
	GroupID    ingressgatewaygroupentity.IngressGatewayGroupID
}

// DeploymentGroupRevisionSpec is a revision row with its slots, mounts, preset values and
// ports.
type DeploymentGroupRevisionSpec struct {
	ImageID                 *entity.ImageID
	ClusterMode             ClusterMode
	ClusterSize             int32
	ResourceOpts            json.RawMessage
	Slots                   []SlotQuantity
	Environ                 json.RawMessage
	RuntimeVariantID        *entity.RuntimeVariantID
	PresetValues            []PresetValue
	RevisionPresetID        *entity.DeploymentPresetID
	ModelMount              ModelMount
	ModelDefinitionOverride json.RawMessage `json:",omitempty"`
	Mounts                  []RevisionMount
	StartupCommand          *string
	BootstrapScript         *string
	CallbackURL             *string
	TerminationGracePeriod  float64
	Ports                   []Port
	HealthCheck             *HealthCheck
	MetricsEndpoint         *MetricsEndpoint
	DeviceModelID           *devicemodelentity.DeviceModelID `json:",omitempty"`
	// CudaDevices is as that of Revision; a value stored without it asks for no whole device.
	CudaDevices int32 `json:",omitempty"`
	// Content is set for a deployment revision whose content is complete; a component stored
	// before has none.
	Content *RevisionContent `json:"content,omitempty"`
}
