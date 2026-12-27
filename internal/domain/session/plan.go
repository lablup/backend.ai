package session

import (
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// Profile is a session profile: the values a session takes when its request gives none, and
// the account the kernels run as. A nil field is a value the profile does not set.
type Profile struct {
	UID               *int32
	MainGID           *int32
	UseSudo           *bool
	ClusterMode       *ClusterMode
	Interpolation     *Interpolation
	ImageID           *entity.ImageID
	Shmem             *int64
	StartupCommand    *string
	BootstrapScript   *string
	BatchTimeoutSec   *int32
	Slots             []SlotInput
	SupplementaryGIDs []int32
	Environ           []EnvironInput
	Mounts            []MountInput
}

// Defaults are the values of the scheduling profile of the resource group a session takes when
// its request gives none.
type Defaults struct {
	Tier                 int32
	Priority             int32
	IsPreemptible        bool
	AgentSelectionPolicy AgentSelectionPolicy
	// CudaShareUnitMemory is the memory in bytes of one cuda.shares. Zero is DefaultCudaShareUnitMemory.
	CudaShareUnitMemory int64
}

// PlannedGroup is a kernel group with every value settled.
type PlannedGroup struct {
	Role         string
	ReplicaCount int32
	ImageID      entity.ImageID
	Resources    []SlotInput
	// CudaDevices is the number of whole devices each kernel of the group asks for, 0 for a
	// request of memory.
	CudaDevices     int32
	DeviceModelID   *devicemodelentity.DeviceModelID
	Shmem           *int64
	Environ         []EnvironInput
	Mounts          []MountInput
	PreopenPorts    []int32
	BootstrapScript *string
	StartupCommand  *string
}

// Plan is a create with every value settled, ready to write.
type Plan struct {
	Name                 string
	Kind                 Kind
	Tier                 int32
	Priority             int32
	IsPreemptible        bool
	ClusterMode          ClusterMode
	ClusterSize          int32
	AgentSelectionPolicy AgentSelectionPolicy
	Interpolation        *Interpolation
	UseSudo              bool
	// UID is the account the kernels run as; nil leaves it to the agent.
	UID               *int32
	MainGID           *int32
	SupplementaryGIDs []int32
	Groups            []PlannedGroup
	BatchStartsAt     *time.Time
	BatchTimeoutSec   *int32
	Tag               *string
	CallbackURL       *string
}

// Resolve settles the values of a create: the request first, then the profiles in order (the
// first that sets a value wins), then the defaults. name is the name of a request that gives
// none. The profile order is the order of the lookup of the store.
func (in CreateInput) Resolve(d Defaults, profiles []Profile, name string) (Plan, error) {
	op := errcode.Create
	groups, err := in.Groups()
	if err != nil {
		return Plan{}, err
	}
	p := Plan{
		Name: name, Kind: KindInteractive,
		Tier: d.Tier, Priority: d.Priority, IsPreemptible: d.IsPreemptible,
		AgentSelectionPolicy: d.AgentSelectionPolicy,
		Tag:                  in.Tag, CallbackURL: in.CallbackURL,
	}
	if in.Name != nil {
		p.Name = *in.Name
	}
	if in.Kind != nil {
		p.Kind = *in.Kind
	}
	if in.Tier != nil {
		p.Tier = *in.Tier
	}
	if in.Priority != nil {
		p.Priority = *in.Priority
	}
	if in.IsPreemptible != nil {
		p.IsPreemptible = *in.IsPreemptible
	}
	if in.AgentSelectionPolicy != nil {
		p.AgentSelectionPolicy = *in.AgentSelectionPolicy
	}
	for _, g := range groups {
		p.ClusterSize += g.replicas()
	}
	p.ClusterMode = SingleNode
	switch {
	case in.ClusterMode != nil:
		p.ClusterMode = *in.ClusterMode
	case first(profiles, func(pr Profile) *ClusterMode { return pr.ClusterMode }) != nil:
		p.ClusterMode = *first(profiles, func(pr Profile) *ClusterMode { return pr.ClusterMode })
	}
	p.Interpolation = in.Interpolation
	if p.Interpolation == nil {
		p.Interpolation = first(profiles, func(pr Profile) *Interpolation { return pr.Interpolation })
	}
	if sudo := first(profiles, func(pr Profile) *bool { return pr.UseSudo }); sudo != nil {
		p.UseSudo = *sudo
	}
	p.UID, p.MainGID = chooseAccount(profiles)
	for _, pr := range profiles {
		for _, g := range pr.SupplementaryGIDs {
			if !slices.Contains(p.SupplementaryGIDs, g) {
				p.SupplementaryGIDs = append(p.SupplementaryGIDs, g)
			}
		}
	}
	if p.Interpolation == nil {
		p.Interpolation = &Interpolation{Delimiters: []Delimiter{{Start: DefaultDelimiterStart, End: DefaultDelimiterEnd}}}
	}
	if in.Batch != nil {
		p.BatchStartsAt, p.BatchTimeoutSec = in.Batch.StartsAt, in.Batch.TimeoutSec
	}
	if p.Kind == KindBatch && p.BatchTimeoutSec == nil {
		p.BatchTimeoutSec = first(profiles, func(pr Profile) *int32 { return pr.BatchTimeoutSec })
	}
	for _, g := range groups {
		pg := PlannedGroup{
			Role: g.Role, ReplicaCount: g.replicas(), DeviceModelID: g.DeviceModelID, Resources: g.Resources, Shmem: g.Shmem,
			Environ: g.Environ, Mounts: g.Mounts, PreopenPorts: g.PreopenPorts, BootstrapScript: g.BootstrapScript,
		}
		switch image := g.ImageID; {
		case image != nil:
			pg.ImageID = *image
		case first(profiles, func(pr Profile) *entity.ImageID { return pr.ImageID }) != nil:
			pg.ImageID = *first(profiles, func(pr Profile) *entity.ImageID { return pr.ImageID })
		default:
			return Plan{}, invalid(op, "no image is given and no session profile sets one")
		}
		if len(pg.Resources) == 0 {
			for _, pr := range profiles {
				if len(pr.Slots) > 0 {
					pg.Resources = pr.Slots
					break
				}
			}
		}
		if len(pg.Resources) == 0 {
			return Plan{}, invalid(op, "no resource is given and no session profile sets one")
		}
		unit := d.CudaShareUnitMemory
		if unit == 0 {
			unit = DefaultCudaShareUnitMemory
		}
		gpu, err := ConvertGPUSlots(pg.Resources, unit)
		if err != nil {
			return Plan{}, err
		}
		pg.Resources, pg.CudaDevices = gpu.Slots, gpu.Devices
		// The conversion keeps the slot cuda.mem for a GPU request only.
		if pg.DeviceModelID != nil && !slices.ContainsFunc(pg.Resources, func(s SlotInput) bool { return s.SlotName == SlotCudaMem }) {
			return Plan{}, invalid(op, "kernel group "+g.Role+" names a device model and requests no GPU")
		}
		if len(pg.Environ) == 0 {
			for _, pr := range profiles {
				if len(pr.Environ) > 0 {
					pg.Environ = pr.Environ
					break
				}
			}
		}
		if len(pg.Mounts) == 0 {
			for _, pr := range profiles {
				if len(pr.Mounts) > 0 {
					pg.Mounts = pr.Mounts
					break
				}
			}
		}
		if pg.Shmem == nil {
			pg.Shmem = first(profiles, func(pr Profile) *int64 { return pr.Shmem })
		}
		if pg.BootstrapScript == nil {
			pg.BootstrapScript = first(profiles, func(pr Profile) *string { return pr.BootstrapScript })
		}
		if p.Kind == KindBatch && in.Batch != nil {
			pg.StartupCommand = &in.Batch.StartupCommand
		} else {
			pg.StartupCommand = first(profiles, func(pr Profile) *string { return pr.StartupCommand })
		}
		if !ShmemFits(pg.Shmem, pg.Resources) {
			return Plan{}, invalid(op, "the shared memory is not smaller than the memory of kernel group "+pg.Role)
		}
		p.Groups = append(p.Groups, pg)
	}
	return p, nil
}

func first[T any](profiles []Profile, get func(Profile) *T) *T {
	for _, pr := range profiles {
		if v := get(pr); v != nil {
			return v
		}
	}
	return nil
}

// Policy is a resource policy as far as the create reads it.
type Policy struct {
	MaxContainersPerSession *int32
	MaxPendingSessionCount  *int32
	MaxTier                 *int32
	AllowSudo               *bool
	UIDMin                  *int32
	UIDMax                  *int32
	// PendingLimits are the limits of the requested slots of the pending sessions by slot
	// name, set when the policy limits them.
	PendingLimits map[string]*big.Rat
	// Pending is the pending usage in the range the policy counts: the owner of the policy in
	// every resource group, or in the resource group of the assignment.
	Pending PendingUsage
}

// PendingUsage is what the unfinished pending sessions of the user hold already.
type PendingUsage struct {
	Count int32
	Slots map[string]*big.Rat
}

// CheckPolicies rejects a plan that is out of a policy: the kernels of a session, the tier, sudo
// and the uid are checked against each policy, and the pending sessions and their slots
// against it with the new session added. The limits of the running sessions are checked when
// the session is placed.
func CheckPolicies(p Plan, policies []Policy) error {
	op := errcode.Create
	for _, pol := range policies {
		if m := pol.MaxContainersPerSession; m != nil && p.ClusterSize > *m {
			return invalid(op, fmt.Sprintf("%d kernels, over the limit %d of the resource policy", p.ClusterSize, *m))
		}
		if m := pol.MaxTier; m != nil && p.Tier > *m {
			return invalid(op, fmt.Sprintf("tier %d is over the limit %d of the resource policy", p.Tier, *m))
		}
		if p.UseSudo && pol.AllowSudo != nil && !*pol.AllowSudo {
			return invalid(op, "the resource policy does not allow sudo")
		}
		if p.UID != nil {
			if (pol.UIDMin != nil && *p.UID < *pol.UIDMin) || (pol.UIDMax != nil && *p.UID > *pol.UIDMax) {
				return invalid(op, fmt.Sprintf("uid %d is out of the range of the resource policy", *p.UID))
			}
		}
		pending := pol.Pending
		if m := pol.MaxPendingSessionCount; m != nil && pending.Count+1 > *m {
			return invalid(op, fmt.Sprintf("%d pending sessions, over the limit %d of the resource policy", pending.Count+1, *m))
		}
		for slot, limit := range pol.PendingLimits {
			used := new(big.Rat).Set(ratOr(pending.Slots[slot]))
			for _, g := range p.Groups {
				for _, s := range g.Resources {
					if s.SlotName != slot {
						continue
					}
					q, _ := new(big.Rat).SetString(s.Quantity)
					used.Add(used, new(big.Rat).Mul(q, big.NewRat(int64(g.ReplicaCount), 1)))
				}
			}
			if used.Cmp(limit) > 0 {
				return invalid(op, fmt.Sprintf("the pending sessions request %s of %s, over the limit %s of the resource policy",
					used.FloatString(2), slot, limit.FloatString(2)))
			}
		}
	}
	return nil
}

func ratOr(r *big.Rat) *big.Rat {
	if r == nil {
		return new(big.Rat)
	}
	return r
}

// The default variable syntax of the service arguments.
const (
	DefaultDelimiterStart = "${{"
	DefaultDelimiterEnd   = "}}"
)

// chooseAccount returns the uid and the main gid: both come from the first place that sets the
// uid; with no uid anywhere, the gid comes from the first place that sets it.
func chooseAccount(profiles []Profile) (uid, gid *int32) {
	for _, pr := range profiles {
		if pr.UID != nil {
			return pr.UID, pr.MainGID
		}
	}
	return nil, first(profiles, func(pr Profile) *int32 { return pr.MainGID })
}

// ShmemFits reports whether the shared memory, nil for none, is smaller than the memory of the
// slots. A create refuses one that is not.
func ShmemFits(shmem *int64, slots []SlotInput) bool {
	if shmem == nil {
		return true
	}
	for _, r := range slots {
		if r.SlotName != "mem" {
			continue
		}
		mem, ok := new(big.Rat).SetString(r.Quantity)
		if ok && big.NewRat(*shmem, 1).Cmp(mem) >= 0 {
			return false
		}
	}
	return true
}
