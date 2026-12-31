package deploymentrevisionpreset

import (
	"encoding/json"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
)

// ClusterMode is the cluster mode of a preset, as the database stores it.
type ClusterMode string

// The cluster modes.
const (
	ClusterSingleNode ClusterMode = "single-node"
	ClusterMultiNode  ClusterMode = "multi-node"
)

// The deployment strategies a preset names.
const (
	// The strategies are the values of the deployment package and must stay equal to them.
	StrategyRolling   = "rolling"
	StrategyBlueGreen = "blue_green"
	StrategyCanary    = "canary"
)

// Slot is the quantity of one resource slot. Quantity is a decimal in the text form of
// PostgreSQL numeric.
type Slot struct {
	Name     string
	Quantity string
}

// Value is the value of a runtime variant preset the preset sets, as text.
type Value struct {
	RuntimeVariantPresetID entity.RuntimeVariantPresetID
	Value                  string
}

// IngressFrontend is an ingress frontend a deployment created from the preset has. A preset is
// used more than once, so it holds no name and no port of the address.
type IngressFrontend struct {
	// TargetPort is the port of the deployment; nil is the route port of the request, and with
	// none the first port of each revision.
	TargetPort *int32
	GroupID    ingressgatewaygroupentity.IngressGatewayGroupID
}

// Defaults are the values a deployment created from the preset starts with.
type Defaults struct {
	// IngressFrontends are the addresses of the deployment. Nil, not specified, is one in the
	// default authenticated group on the first port; empty is none.
	IngressFrontends []IngressFrontend
	ReplicaCount     int32
	// RevisionHistoryLimit is nil when the preset leaves it to the deployment (10 at creation).
	RevisionHistoryLimit *int32
	Strategy             string
	StrategySettings     json.RawMessage
}

// Preset is a deployment revision preset as the layers exchange it.
type Preset struct {
	ID               entity.DeploymentPresetID
	RuntimeVariantID entity.RuntimeVariantID
	Name             string
	Description      *string
	Rank             int32
	ImageID          entity.ImageID
	ClusterMode      ClusterMode
	ClusterSize      int32
	// ResourceOpts and Environ are JSON objects of text values.
	ResourceOpts    json.RawMessage
	Slots           []Slot
	StartupCommand  *string
	BootstrapScript *string
	Environ         json.RawMessage
	// ModelDefinition is nil when the preset has none.
	ModelDefinition json.RawMessage
	Values          []Value
	Defaults        Defaults
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// Type is the entity type of a deployment revision preset.
func Type() entity.Type { return entity.DeploymentPresetKind{}.Type() }
