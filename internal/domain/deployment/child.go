package deployment

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/metricsendpoint"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// RevisionKind is the field kind of a row of deployment_revisions. The owner of a row is its
// deployment.
type RevisionKind struct{}

// FieldType returns "deployment_revision".
func (RevisionKind) FieldType() entity.Type { return "deployment_revision" }

// RevisionID identifies a revision.
type RevisionID = entity.FieldID[RevisionKind]

// AccessTokenKind is the field kind of a row of deployment_access_tokens.
type AccessTokenKind struct{}

// FieldType returns "deployment_access_token".
func (AccessTokenKind) FieldType() entity.Type { return "deployment_access_token" }

// AccessTokenID identifies an access token.
type AccessTokenID = entity.FieldID[AccessTokenKind]

// AutoScalingRuleKind is the field kind of a row of deployment_auto_scaling_rules.
type AutoScalingRuleKind struct{}

// FieldType returns "deployment_auto_scaling_rule".
func (AutoScalingRuleKind) FieldType() entity.Type { return "deployment_auto_scaling_rule" }

// AutoScalingRuleID identifies an auto scaling rule.
type AutoScalingRuleID = entity.FieldID[AutoScalingRuleKind]

// ClusterMode is the cluster mode of a revision, as the database stores it.
type ClusterMode string

// The cluster modes.
const (
	ClusterSingleNode ClusterMode = "single-node"
	ClusterMultiNode  ClusterMode = "multi-node"
)

// PortProtocol is the protocol of a port of a revision, one of the protocols of a service port
// of an image.
type PortProtocol string

// The port protocols.
const (
	PortTCP     PortProtocol = "tcp"
	PortHTTP    PortProtocol = "http"
	PortPreopen PortProtocol = "preopen"
	PortVNC     PortProtocol = "vnc"
	PortRDP     PortProtocol = "rdp"
)

// Port is a port the containers of a revision take.
type Port struct {
	Port     int32
	Protocol PortProtocol
}

// HealthCheck is how the replicas of a revision are checked. A revision without it is
// healthy while its process runs. The times are seconds.
type HealthCheck struct {
	Port               int32
	Path               string
	Interval           float64
	MaxRetries         int32
	InitialDelay       float64
	MaxWaitTime        float64
	ExpectedStatusCode int32
}

// HealthCheckInput is the health check of a request. A value left out takes the default of
// the health check of a model definition.
type HealthCheckInput struct {
	Port               int32
	Path               *string
	Interval           *float64
	MaxRetries         *int32
	InitialDelay       *float64
	MaxWaitTime        *float64
	ExpectedStatusCode *int32
}

// MetricsEndpoint is where the metrics of a replica are read.
type MetricsEndpoint = metricsendpoint.Endpoint

// The mount permissions, as the database stores them.
const (
	MountReadOnly  = "ro"
	MountReadWrite = "rw"
)

// Defaults of a new deployment and revision a request and a preset leave out.
const (
	DefaultReplicaCount           int32 = 1
	DefaultRevisionHistoryLimit   int32 = 10
	DefaultModelMountDestination        = "/models"
	DefaultTerminationGracePeriod       = 30.0
	// The defaults of a health check.
	DefaultHealthCheckPath                     = "/health"
	DefaultHealthCheckInterval                 = 10.0
	DefaultHealthCheckMaxRetries         int32 = 10
	DefaultHealthCheckInitialDelay             = 60.0
	DefaultHealthCheckMaxWaitTime              = 15.0
	DefaultHealthCheckExpectedStatusCode int32 = 200
	// MaxAgents is the number of agents a deployment links at creation at most.
	MaxAgents = 100
)

// SlotQuantity is the quantity of one resource slot of a revision. Quantity is a decimal in
// the text form of PostgreSQL numeric.
type SlotQuantity struct {
	TypeID   entity.ResourceSlotTypeID
	SlotName string
	Quantity string
}

// PresetValue is the value of a runtime variant preset a revision sets.
type PresetValue struct {
	RuntimeVariantPresetID *entity.RuntimeVariantPresetID
	PresetTarget           string
	ValueType              string
	Key                    string
	Value                  string
}

// ModelMount is the model folder of a revision and where it is mounted. VFolderID is nil after
// the folder is purged.
type ModelMount struct {
	VFolderID      *entity.VFolderID
	Destination    string
	Subpath        *string
	Permission     string
	DefinitionPath *string
}

// RevisionMount is an extra folder a revision mounts.
type RevisionMount struct {
	VFolderID   *entity.VFolderID
	Destination *string
	Permission  string
	Subpath     *string
}

// Revision is a revision of a deployment as the layers exchange it.
type Revision struct {
	ID              RevisionID
	DeploymentID    entity.DeploymentID
	RevisionNumber  int32
	ImageID         *entity.ImageID
	ResourceGroupID *entity.ResourceGroupID
	ClusterMode     ClusterMode
	ClusterSize     int32
	ResourceOpts    json.RawMessage
	Slots           []SlotQuantity
	// CudaDevices is the number of whole GPU devices each kernel asks for; 0 is a request of the
	// memory of the slot cuda.mem.
	CudaDevices            int32
	Environ                json.RawMessage
	Mounts                 []RevisionMount
	StartupCommand         *string
	BootstrapScript        *string
	CallbackURL            *string
	TerminationGracePeriod float64
	Ports                  []Port
	HealthCheck            *HealthCheck
	MetricsEndpoint        *MetricsEndpoint
	// DeviceModelID is the device model the revision asks for; nil asks for no particular one.
	DeviceModelID *devicemodelentity.DeviceModelID
	CreatedAt     time.Time
	// ActivatedAt is the time the revision last became the current revision of its deployment;
	// nil when it never did.
	ActivatedAt *time.Time
	Recipe      recipeentity.Source
}

// SlotInput is a resource slot of a request: the name of a resource slot type and a quantity.
type SlotInput = resourceopts.Slot

// PresetValueInput is the value a request sets for a runtime variant preset.
type PresetValueInput struct {
	RuntimeVariantPresetID entity.RuntimeVariantPresetID
	Value                  string
}

// ModelMountInput is the model folder of a request.
type ModelMountInput struct {
	VFolderID      entity.VFolderID
	Destination    *string
	Subpath        *string
	Permission     *string
	DefinitionPath *string
}

// MountInput is an extra folder of a request.
type MountInput struct {
	VFolderID   entity.VFolderID
	Destination *string
	Permission  *string
	Subpath     *string
}

// RevisionInput is the input of a revision, of the creation of a deployment and of the add of a
// revision. A value left out comes from the preset, then from the default.
type RevisionInput struct {
	PresetID               *entity.DeploymentPresetID
	RuntimeVariantID       *entity.RuntimeVariantID
	ImageID                *entity.ImageID
	ClusterMode            *ClusterMode
	ClusterSize            *int32
	Slots                  []SlotInput
	ResourceOpts           json.RawMessage
	Environ                json.RawMessage
	PresetValues           []PresetValueInput
	ModelMount             *ModelMountInput
	Ports                  []Port
	HealthCheck            *HealthCheckInput
	MetricsEndpoint        *MetricsEndpoint
	ModelDefinition        json.RawMessage
	Mounts                 []MountInput
	StartupCommand         *string
	BootstrapScript        *string
	CallbackURL            *string
	TerminationGracePeriod *float64
	// DeviceModelID is the device model the sessions of the revision ask for. It is given with a
	// GPU request only, of the request or of the preset.
	DeviceModelID *devicemodelentity.DeviceModelID
	// Activate makes the revision the target revision in the same transaction. The first
	// revision of a deployment is always activated.
	Activate bool
}

// CreateInput is the input of the creation of a deployment with its first revision.
type CreateInput struct {
	ProjectID       entity.ProjectID
	ResourceGroupID entity.ResourceGroupID
	Name            string
	Tags            []string
	OpenToPublic    *bool
	// RoutePort is the port the route opens; nil chooses none.
	RoutePort *int32
	// Frontends are the ingress frontends asked for. Nil is one frontend in the default group
	// of the public setting on the route port, and an empty list is none. With a list,
	// OpenToPublic, that of the preset and RoutePort are not read.
	Frontends            []FrontendInput
	ReplicaCount         *int32
	Strategy             *string
	StrategySettings     json.RawMessage
	RevisionHistoryLimit *int32
	AgentIDs             []entity.AgentID
	Revision             RevisionInput
	// Recipe is the recipe the API settles the input from before the store runs; the store never
	// sees it.
	Recipe *recipeentity.Request
	// RecipeDeviceModelID is the device model the recipe of the request names.
	RecipeDeviceModelID *devicemodelentity.DeviceModelID
	// Started is the recipe the input was settled from: the first revision keeps it, and the
	// create asks the READ of the recipe and holds its row.
	Started *recipeentity.Start
}

// AddRevisionInput is the input of the add of a revision to a deployment.
type AddRevisionInput struct {
	DeploymentID entity.DeploymentID
	Revision     RevisionInput
	// Recipe, RecipeDeviceModelID and Started are as those of CreateInput.
	Recipe              *recipeentity.Request
	RecipeDeviceModelID *devicemodelentity.DeviceModelID
	Started             *recipeentity.Start
}

// ActivateInput is the input of the activation of a revision.
type ActivateInput struct {
	DeploymentID entity.DeploymentID
	RevisionID   RevisionID
}

// AccessToken is an access token of a deployment. The token text is not here: only the
// creation answers it.
type AccessToken struct {
	ID           AccessTokenID
	DeploymentID entity.DeploymentID
	ExpiresAt    *time.Time
	CreatedAt    time.Time
}

// CreatedAccessToken is the access token a creation made and its token text, which no read
// answers.
type CreatedAccessToken struct {
	AccessToken AccessToken
	Token       string
}

// AccessTokenInput is the input of the creation of an access token.
type AccessTokenInput struct {
	ExpiresAt *time.Time
}

// AutoScalingRule is a rule that sets the number of replicas from a metric.
type AutoScalingRule struct {
	ID              AutoScalingRuleID
	DeploymentID    entity.DeploymentID
	MinThreshold    *string
	MaxThreshold    *string
	StepSize        int32
	CooldownSeconds int32
	MinReplicas     *int32
	MaxReplicas     *int32
	MetricPresetID  entity.MetricPresetID
	CreatedAt       time.Time
	UpdatedAt       time.Time
	LastTriggeredAt *time.Time
}

// RuleInput is the input of the creation of a rule. Thresholds are decimals in text.
type RuleInput struct {
	MetricPresetID  entity.MetricPresetID
	StepSize        int32
	CooldownSeconds int32
	MinThreshold    *string
	MaxThreshold    *string
	MinReplicas     *int32
	MaxReplicas     *int32
}

// RuleUpdate is the input of an update of a rule. A field left out stays, and a threshold or a
// replica bound sent as null is cleared.
type RuleUpdate struct {
	MetricPresetID  *entity.MetricPresetID
	StepSize        *int32
	CooldownSeconds *int32
	MinThreshold    Nullable[string]
	MaxThreshold    Nullable[string]
	MinReplicas     Nullable[int32]
	MaxReplicas     Nullable[int32]
}

// Nullable is a value of an update that is left out (Set false), cleared (Set, Null) or set.
type Nullable[T any] struct {
	Set   bool
	Null  bool
	Value T
}

// RuleUpdateItem is one rule of a partial bulk update.
type RuleUpdateItem struct {
	ID    AutoScalingRuleID
	Input RuleUpdate
}

// AgentPair is one deployment and one agent.
type AgentPair struct {
	DeploymentID entity.DeploymentID
	AgentID      entity.AgentID
}

// AgentPairFailure is a pair a partial bulk link or unlink did not process.
type AgentPairFailure struct {
	Pair AgentPair
	Err  error
}

// AgentPairs is the answer of a partial bulk link or unlink.
type AgentPairs struct {
	Successes []AgentPair
	Failed    []AgentPairFailure
}

// Group is a replica group as the layers exchange it.
type Group struct {
	ID                         ReplicaGroupID
	DeploymentID               entity.DeploymentID
	CurrentRevisionID          *uuid.UUID
	TargetRevisionID           *uuid.UUID
	DesiredCurrentReplicaCount int32
	DesiredTargetReplicaCount  int32
	TrafficWeight              int32
	SessionGroupID             entity.SessionGroupID
	State                      GroupState
	CreatedAt                  time.Time
	UpdatedAt                  time.Time
}

// Replica is a replica as the layers exchange it. SessionID is the session whose replica_id
// names the replica, and HealthState the observed state of its health check, nil before the
// first one.
type Replica struct {
	ID             ReplicaID
	DeploymentID   entity.DeploymentID
	ReplicaGroupID ReplicaGroupID
	RevisionID     *uuid.UUID
	SessionID      *entity.SessionID
	State          ReplicaState
	Traffic        Traffic
	HealthState    *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// Agent is the relation between a deployment and an agent.
type Agent = AgentPair

// Search is the input of a search of the rows of a deployment: its revisions, replica groups,
// replicas, access tokens, auto scaling rules and agents.
type Search[F any, O comparable] struct {
	Filter F
	// Order is the list of order keys, the first key first. Nil is the default order.
	Order []query.Order[O]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in Search[F, O]) OffsetPage() query.Page { return in.Page }

// RevisionFilter is the filter of the revision search. The conditions that are set apply
// together.
type RevisionFilter struct {
	ID              *query.UUIDFilter
	DeploymentID    *query.UUIDFilter
	RevisionNumber  *query.IntFilter
	ImageID         *query.UUIDFilter
	ResourceGroupID *query.UUIDFilter
	ClusterMode     *query.EnumFilter[ClusterMode]
	ClusterSize     *query.IntFilter
	CreatedAt       *query.TimeFilter

	And []RevisionFilter
	Or  []RevisionFilter
	Not []RevisionFilter
}

// RevisionOrder is a field the revision search sorts by.
type RevisionOrder int

// The revision order fields.
const (
	OrderRevisionNumber RevisionOrder = iota
	OrderRevisionCreatedAt
)

// GroupFilter is the filter of the replica group search.
type GroupFilter struct {
	ID                *query.UUIDFilter
	State             *query.EnumFilter[GroupState]
	CurrentRevisionID *query.UUIDFilter
	TargetRevisionID  *query.UUIDFilter
	TrafficWeight     *query.IntFilter
	CreatedAt         *query.TimeFilter
	UpdatedAt         *query.TimeFilter
}

// GroupOrder is a field the replica group search sorts by.
type GroupOrder int

// The replica group order fields.
const (
	OrderGroupCreatedAt GroupOrder = iota
	OrderGroupUpdatedAt
)

// ReplicaFilter is the filter of the replica search. HealthState and SessionID filter columns
// of other tables and are rejected by the store.
type ReplicaFilter struct {
	ID             *query.UUIDFilter
	DeploymentID   *query.UUIDFilter
	ReplicaGroupID *query.UUIDFilter
	RevisionID     *query.UUIDFilter
	State          *query.EnumFilter[ReplicaState]
	Traffic        *query.EnumFilter[Traffic]
	CreatedAt      *query.TimeFilter
	UpdatedAt      *query.TimeFilter
	// SessionID is the session whose replica_id names the replica, HealthState the observed state
	// of its health check.
	SessionID   *query.UUIDFilter
	HealthState *query.StringFilter

	And []ReplicaFilter
	Or  []ReplicaFilter
	Not []ReplicaFilter
}

// ReplicaOrder is a field the replica search sorts by.
type ReplicaOrder int

// The replica order fields.
const (
	OrderReplicaCreatedAt ReplicaOrder = iota
	OrderReplicaUpdatedAt
)

// AccessTokenOrder is a field the access token search sorts by.
type AccessTokenOrder int

// The access token order fields.
const (
	OrderTokenCreatedAt AccessTokenOrder = iota
	OrderTokenExpiresAt
)

// AccessTokenFilter is the filter of the access token search.
type AccessTokenFilter struct {
	ID        *query.UUIDFilter
	ExpiresAt *query.TimeFilter
	CreatedAt *query.TimeFilter
}

// RuleOrder is a field the auto scaling rule search sorts by.
type RuleOrder int

// The rule order fields.
const (
	OrderRuleCreatedAt RuleOrder = iota
	OrderRuleUpdatedAt
)

// RuleFilter is the filter of the auto scaling rule search.
type RuleFilter struct {
	ID              *query.UUIDFilter
	MetricPresetID  *query.UUIDFilter
	StepSize        *query.IntFilter
	CooldownSeconds *query.IntFilter
	CreatedAt       *query.TimeFilter
	UpdatedAt       *query.TimeFilter
}

// AgentFilter is the filter of the search of the agents of a deployment.
type AgentFilter struct {
	AgentID      *query.UUIDFilter
	DeploymentID *query.UUIDFilter
}

// AgentOrder is a field the search of the agents of a deployment sorts by.
type AgentOrder int

// The agent order fields.
const (
	OrderAgentID AgentOrder = iota
)

// Scope is the scope of the scoped search of deployments. The lists are ORed. A user scope is
// the user the deployment belongs to.
type Scope struct {
	Domains  []entity.DomainID
	Projects []entity.ProjectID
	Users    []entity.UserID
}

// Runtime returns the scopes as the gate sees them.
func (s Scope) Runtime() []entity.RuntimeID {
	out := make([]entity.RuntimeID, 0, len(s.Domains)+len(s.Projects)+len(s.Users))
	for _, id := range s.Domains {
		out = append(out, id.Runtime())
	}
	for _, id := range s.Projects {
		out = append(out, id.Runtime())
	}
	for _, id := range s.Users {
		out = append(out, id.Runtime())
	}
	return out
}

// Strategy is a deployment strategy the server offers.
type Strategy struct {
	Name           string
	SettingsSchema json.RawMessage
}
