package session

import (
	"fmt"
	"math/big"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	recipeentity "github.com/lablup/backend.ai/internal/domain/entity/recipe"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// Limits of a create.
const (
	MaxBootstrapScriptLength = 65536
	MaxEnvironKeyLength      = 256
	MaxSlotNameLength        = 64
	MaxRoleLength            = 16
	MainRole                 = "main"
	SubRole                  = "sub"
	// MaxPort is the highest port a kernel opens.
	MaxPort = 65535
)

// DefaultMountPermission is the permission of a mount that names none.
const DefaultMountPermission = "ro"

// reservedPort reports whether the kernel runner uses the port.
func reservedPort(p int32) bool {
	switch p {
	case 2000, 2001, 2200, 7681:
		return true
	}
	return false
}

// SlotInput is a requested quantity of a resource slot.
type SlotInput = resourceopts.Slot

// EnvironInput is an environment variable of a kernel group.
type EnvironInput struct {
	Key   string
	Value string
}

// MountInput is a virtual folder a kernel group mounts.
type MountInput struct {
	VFolderID        entity.VFolderID
	Subpath          *string
	MountDestination *string
	Permission       *string
}

// KernelGroupInput is the execution setting of one role.
type KernelGroupInput struct {
	Role         string
	ReplicaCount *int32
	ImageID      *entity.ImageID
	// DeviceModelID is the device model the group asks for; nil asks for no particular one. It
	// is given with a GPU request only.
	DeviceModelID   *devicemodelentity.DeviceModelID
	Resources       []SlotInput
	Shmem           *int64
	Environ         []EnvironInput
	Mounts          []MountInput
	PreopenPorts    []int32
	BootstrapScript *string
}

// BatchInput is the batch setting of a batch session.
type BatchInput struct {
	StartupCommand string
	StartsAt       *time.Time
	TimeoutSec     *int32
}

// CreateInput is the input of a create. KernelGroup holds the values of the single group the
// top level of the request gives; KernelGroups replaces it.
type CreateInput struct {
	ProjectID            entity.ProjectID
	UserID               *entity.UserID
	Name                 *string
	Kind                 *Kind
	KernelGroup          KernelGroupInput
	ClusterSize          *int32
	KernelGroups         []KernelGroupInput
	ClusterMode          *ClusterMode
	Tier                 *int32
	Priority             *int32
	IsPreemptible        *bool
	AgentSelectionPolicy *AgentSelectionPolicy
	Interpolation        *Interpolation
	ResourceGroupID      *entity.ResourceGroupID
	AgentIDs             []entity.AgentID
	Dependencies         []entity.SessionID
	NetworkID            *entity.NetworkID
	SessionGroupID       *entity.SessionGroupID
	Tag                  *string
	CallbackURL          *string
	Batch                *BatchInput
	// RunsImageCommand chooses that the kernels of every group run the command of their image
	// (ImageCommand); nil is false. It is for an interactive session, and a startup command is
	// run instead of it.
	RunsImageCommand *bool
	// IngressFrontends are the ingress gateway groups of apps of the main kernel. Nil, left
	// out, and an empty list, no address when an app is started, are apart.
	IngressFrontends []AppFrontendInput
	// SessionTemplateID is the template the API fills the input with (sessiontemplateapi.Apply)
	// before the store runs; the store never sees it.
	SessionTemplateID *uuid.UUID
	// Recipe is the recipe the API settles the input from (recipeapi.WithRecipes) before the
	// store runs; the store never sees it.
	Recipe *recipeentity.Request
	// RecipeDeviceModelID is the device model the recipe of the request names.
	RecipeDeviceModelID *devicemodelentity.DeviceModelID
	// Started is the recipe the input was settled from: the session keeps it, and the create
	// asks the READ of the recipe and holds its row.
	Started *recipeentity.Start
}

func isEnvironKey(s string) bool {
	return regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`).MatchString(s)
}

// environRefusal is why a session request may not name an environment variable name, and "" for
// a name it takes.
func environRefusal(name string) string {
	if len(name) < 1 || len(name) > MaxEnvironKeyLength || !isEnvironKey(name) {
		return fmt.Sprintf("%q is not an environment variable name", name)
	}
	return ""
}

func isRole(s string) bool { return regexp.MustCompile(`^[a-z][a-z0-9_-]*$`).MatchString(s) }

// Validate checks what the input alone shows: the lengths, the ranges and the shape of the
// kernel groups. What needs the database (the references, the policies) is checked by the store.
func (in CreateInput) Validate() error { return in.validate(environRefusal) }

// ValidateReplica is Validate for the session of a replica, which takes every environment
// variable name a kernel takes (resourceopts.EnvironNameRefusal).
func (in CreateInput) ValidateReplica() error {
	return in.validate(resourceopts.EnvironNameRefusal)
}

// validate is Validate with the rule of the environment variable names.
func (in CreateInput) validate(refusal func(name string) string) error {
	op := errcode.Create
	if in.Name != nil {
		if err := checkName(op, *in.Name); err != nil {
			return err
		}
	}
	if in.Tag != nil {
		if err := checkTag(op, *in.Tag); err != nil {
			return err
		}
	}
	if in.Kind != nil && *in.Kind != KindInteractive && *in.Kind != KindBatch {
		return invalid(op, "a request creates an interactive or a batch session")
	}
	if in.Tier != nil && (*in.Tier < MinTier || *in.Tier > MaxTier) {
		return invalid(op, fmt.Sprintf("tier %d is out of 0 to 100", *in.Tier))
	}
	if in.Interpolation != nil && len(in.Interpolation.Delimiters) == 0 {
		return invalid(op, "interpolation needs at least one delimiter")
	}
	if in.Kind != nil && *in.Kind == KindBatch && in.Batch == nil {
		return invalid(op, "a batch session needs the batch setting")
	}
	if in.Batch != nil && (in.Kind == nil || *in.Kind != KindBatch) {
		return invalid(op, "the batch setting is for a batch session")
	}
	if in.Batch != nil && strings.TrimSpace(in.Batch.StartupCommand) == "" {
		return invalid(op, "the startup command of a batch session is not empty or blank")
	}
	if in.Batch != nil && in.Batch.TimeoutSec != nil && *in.Batch.TimeoutSec < 1 {
		return invalid(op, "the batch timeout is at least 1 second")
	}
	if in.ChoosesImageCommand() && in.Kind != nil && *in.Kind != KindInteractive {
		return invalid(op, "only an interactive session runs the command of its image")
	}
	if len(in.Dependencies) > MaxBulkItems || len(in.AgentIDs) > MaxBulkItems {
		return invalid(op, "too many dependencies or agents")
	}
	if err := validateFrontends(in.IngressFrontends); err != nil {
		return err
	}
	groups, err := in.Groups()
	if err != nil {
		return err
	}
	for _, g := range groups {
		if err := g.validate(refusal); err != nil {
			return err
		}
	}
	return nil
}

// ChoosesImageCommand reports whether the request chooses the command of the image.
func (in CreateInput) ChoosesImageCommand() bool {
	return in.RunsImageCommand != nil && *in.RunsImageCommand
}

// Groups returns the kernel groups of the request: KernelGroups, or the groups the top level
// gives. Cluster size 1 is the main group, and a larger one the main group of one kernel and
// the sub group of the others.
func (in CreateInput) Groups() ([]KernelGroupInput, error) {
	op := errcode.Create
	if len(in.KernelGroups) > 0 {
		if in.ClusterSize != nil || len(in.KernelGroup.Resources) > 0 || in.KernelGroup.ImageID != nil || in.KernelGroup.DeviceModelID != nil {
			return nil, invalid(op, "kernelGroups replaces clusterSize, imageId, resources and deviceModelId")
		}
		var main int
		roles := make(map[string]struct{}, len(in.KernelGroups))
		total := int32(0)
		for _, g := range in.KernelGroups {
			if !isRole(g.Role) || len(g.Role) > MaxRoleLength {
				return nil, invalid(op, fmt.Sprintf("role %q is not a name of 1 to %d lower case characters", g.Role, MaxRoleLength))
			}
			if _, dup := roles[g.Role]; dup {
				return nil, invalid(op, fmt.Sprintf("role %q is given twice", g.Role))
			}
			roles[g.Role] = struct{}{}
			if g.Role == MainRole {
				main++
			}
			total += g.replicas()
		}
		if main != 1 {
			return nil, invalid(op, "exactly one kernel group has the role main")
		}
		if total > MaxClusterSize {
			return nil, invalid(op, fmt.Sprintf("%d kernels, over the limit %d", total, MaxClusterSize))
		}
		return in.KernelGroups, nil
	}
	size := int32(1)
	if in.ClusterSize != nil {
		size = *in.ClusterSize
	}
	if size < 1 || size > MaxClusterSize {
		return nil, invalid(op, fmt.Sprintf("clusterSize %d is out of 1 to %d", size, MaxClusterSize))
	}
	main := in.KernelGroup
	main.Role, main.ReplicaCount = MainRole, ptr(int32(1))
	if size == 1 {
		return []KernelGroupInput{main}, nil
	}
	sub := in.KernelGroup
	sub.Role, sub.ReplicaCount = SubRole, ptr(size-1)
	return []KernelGroupInput{main, sub}, nil
}

// MaxClusterSize is the number of kernels of a session at most.
const MaxClusterSize = 100

func ptr[T any](v T) *T { return &v }

func (g KernelGroupInput) replicas() int32 {
	if g.ReplicaCount == nil {
		return 1
	}
	return *g.ReplicaCount
}

func (g KernelGroupInput) validate(refusal func(name string) string) error {
	op := errcode.Create
	if g.replicas() < 1 {
		return invalid(op, "replicaCount is at least 1")
	}
	if g.BootstrapScript != nil && utf8.RuneCountInString(*g.BootstrapScript) > MaxBootstrapScriptLength {
		return invalid(op, fmt.Sprintf("the bootstrap script is over %d characters", MaxBootstrapScriptLength))
	}
	slots := make(map[string]*big.Rat, len(g.Resources))
	for _, s := range g.Resources {
		if n := utf8.RuneCountInString(s.SlotName); n < 1 || n > MaxSlotNameLength {
			return invalid(op, "a slot name has 1 to 64 characters")
		}
		q, ok := new(big.Rat).SetString(s.Quantity)
		if !ok || q.Sign() < 0 {
			return invalid(op, fmt.Sprintf("the quantity of %s is not a non-negative number", s.SlotName))
		}
		if _, dup := slots[s.SlotName]; dup {
			return invalid(op, fmt.Sprintf("slot %s is given twice", s.SlotName))
		}
		slots[s.SlotName] = q
	}
	if mem, ok := slots["mem"]; ok && g.Shmem != nil && new(big.Rat).SetInt64(*g.Shmem).Cmp(mem) >= 0 {
		return invalid(op, "shmem must be smaller than the memory")
	}
	if g.Shmem != nil && *g.Shmem < 0 {
		return invalid(op, "shmem is not negative")
	}
	keys := make(map[string]struct{}, len(g.Environ))
	for _, e := range g.Environ {
		if why := refusal(e.Key); why != "" {
			return invalid(op, why)
		}
		if _, dup := keys[e.Key]; dup {
			return invalid(op, fmt.Sprintf("environment variable %s is given twice", e.Key))
		}
		keys[e.Key] = struct{}{}
	}
	for _, p := range g.PreopenPorts {
		if p < 1 || p > MaxPort {
			return invalid(op, fmt.Sprintf("port %d is out of 1 to %d", p, MaxPort))
		}
		if reservedPort(p) {
			return invalid(op, fmt.Sprintf("port %d is reserved", p))
		}
	}
	return CheckMountDestinations(g.Mounts)
}

// Destination is the mount path inside the container: the given one, or the folder name under
// /home/work once WithDefaultDestination has set it. It is empty before that.
func (m MountInput) Destination() string {
	if m.MountDestination == nil {
		return ""
	}
	return *m.MountDestination
}

// WithDefaultDestination returns the mount with /home/work/<name> as the destination when it
// names none.
func (m MountInput) WithDefaultDestination(name string) MountInput {
	if m.Destination() == "" {
		d := "/home/work/" + name
		m.MountDestination = &d
	}
	return m
}

// CheckMountDestinations rejects two mounts of one destination. A mount with no destination
// is not compared.
func CheckMountDestinations(mounts []MountInput) error {
	dests := make(map[string]struct{}, len(mounts))
	for _, m := range mounts {
		d := m.Destination()
		if d == "" {
			continue
		}
		if _, dup := dests[d]; dup {
			return invalid(errcode.Create, fmt.Sprintf("mount destination %s is given twice", d))
		}
		dests[d] = struct{}{}
	}
	return nil
}
