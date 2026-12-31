package sessiontemplate

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
)

// Type is the entity type of a session template.
func Type() entity.Type { return entity.SessionTemplateKind{}.Type() }

// Environ is an environment variable of a kernel group.
type Environ struct {
	Key   string
	Value string
}

// Slot is the quantity of a resource slot of a kernel group. Quantity is a decimal.
type Slot struct {
	SlotName string
	Quantity string
}

// Mount is a virtual folder a kernel group mounts. Permission is "ro" or "rw", or nil for the
// default of the session create.
type Mount struct {
	VFolderID        entity.VFolderID
	Subpath          string
	MountDestination string
	Permission       *string
}

// KernelGroup is the settings of one role of a template.
type KernelGroup struct {
	// ID is the id of the kernel group row; the zero value in an input.
	ID              uuid.UUID
	Role            string
	ReplicaCount    int32
	ImageID         *entity.ImageID
	Shmem           *int64
	StartupCommand  *string
	BootstrapScript *string
	Environ         []Environ
	ResourceSlots   []Slot
	Mounts          []Mount
}

// IngressFrontend is the ingress gateway group a template names for an app of the main kernel
// of its sessions. GroupID is nil when the group was deleted; an input always names one.
type IngressFrontend struct {
	AppName string
	GroupID *ingressgatewaygroup.IngressGatewayGroupID
}

// SessionTemplate is a session template as the layers exchange it.
type SessionTemplate struct {
	ID              entity.SessionTemplateID
	Name            string
	DomainID        entity.DomainID
	ProjectID       *entity.ProjectID
	UserID          entity.UserID
	SessionType     string
	ClusterMode     string
	Tag             *string
	ResourceGroupID *entity.ResourceGroupID
	AgentIDs        []entity.AgentID
	KernelGroups    []KernelGroup
	// IngressFrontends is nil when the template does not specify them. An empty list is apart
	// from that: no address is made for any app of its sessions.
	IngressFrontends []IngressFrontend
	State            lifecycle.State
	CreatedAt        time.Time
	UpdatedAt        time.Time
	DeletedAt        *time.Time
}

// The session types and the cluster modes a template holds, as the database stores them.
const (
	SessionInteractive = "interactive"
	SessionBatch       = "batch"
	SessionInference   = "inference"
	SessionSystem      = "system"
	ClusterSingleNode  = "single-node"
	ClusterMultiNode   = "multi-node"
)
