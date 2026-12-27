package recipestore

import (
	"math/big"
	"strings"

	"github.com/google/uuid"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/session"
)

// The values the settings of a recipe write for the cluster mode.
const (
	clusterSingleNode = "SINGLE_NODE"
	clusterMultiNode  = "MULTI_NODE"
)

// workload is what a configuration asks in one resource group.
type workload struct {
	mode     session.ClusterMode
	replicas int32
	groups   []kernelGroup
}

// kernelGroup is count kernels of one image and request.
type kernelGroup struct {
	image *uuid.UUID
	slots []session.SlotInput
	count int32
}

func imageOf(r *recipe.Reference) *uuid.UUID {
	if r != nil {
		if id, ok := r.ID(); ok {
			return &id
		}
	}
	return nil
}

func slotsOf(slots []recipe.Slot) []session.SlotInput {
	out := make([]session.SlotInput, len(slots))
	for i, s := range slots {
		out[i] = session.SlotInput{SlotName: s.SlotName, Quantity: s.Quantity}
	}
	return out
}

func valueOr(v *int32, fallback int32) int32 {
	if v == nil {
		return fallback
	}
	return *v
}

func modeOf(v *string, fallback session.ClusterMode) session.ClusterMode {
	if v == nil {
		return fallback
	}
	switch *v {
	case clusterMultiNode:
		return session.MultiNode
	case clusterSingleNode:
		return session.SingleNode
	}
	return fallback
}

// workload is that of the settings in the group. A session takes what it leaves out from the
// session profiles of the group.
func (f suggestFacts) workload(settings recipe.Settings, g *groupFacts) workload {
	out := workload{mode: session.SingleNode, replicas: 1}
	var written *int32
	switch s := settings.(type) {
	case *recipe.SessionSettings:
		var image *uuid.UUID
		var slots []session.SlotInput
		for _, id := range g.profileIDs {
			p := f.profiles[id]
			if image == nil && p.ImageID != nil {
				image = new(p.ImageID.UUID())
			}
			if slots == nil {
				slots = p.Slots
			}
		}
		for _, id := range g.profileIDs {
			if m := f.profiles[id].ClusterMode; m != nil {
				out.mode = *m
				break
			}
		}
		out.mode = modeOf(s.ClusterMode, out.mode)
		add := func(v recipe.GroupValues, count int32) {
			group := kernelGroup{image: imageOf(v.ImageID), slots: slotsOf(v.Resources), count: count}
			if group.image == nil {
				group.image = image
			}
			if len(group.slots) == 0 {
				group.slots = slots
			}
			out.groups = append(out.groups, group)
		}
		if len(s.KernelGroups) == 0 {
			add(s.GroupValues, valueOr(s.ClusterSize, 1))
		}
		for _, k := range s.KernelGroups {
			add(k.GroupValues, valueOr(k.ReplicaCount, 1))
		}
	case *recipe.DeploymentSettings:
		written = s.ReplicaCount
		if r := s.InitialRevision; r != nil {
			out.revision(r.RevisionValues)
		}
	case *recipe.ModelDeploymentSettings:
		written = s.ReplicaCount
		if r := s.InitialRevision; r != nil {
			out.revision(r.RevisionValues)
		}
	}
	switch {
	case f.target.replicas != nil:
		out.replicas = *f.target.replicas
	case written != nil:
		out.replicas = max(*written, 1)
	}
	return out
}

func (w *workload) revision(r recipe.RevisionValues) {
	w.mode = modeOf(r.ClusterMode, w.mode)
	w.groups = []kernelGroup{{image: imageOf(r.ImageID), slots: slotsOf(r.ResourceSlots), count: valueOr(r.ClusterSize, 1)}}
}

// fit computes how the workload fits the group on the device model. A zero model is a CPU
// configuration.
func (f suggestFacts) fit(w workload, g *groupFacts, device recipe.SuggestionDevice) (recipe.Fit, error) {
	var kernels []session.FitKernel
	demand := session.Quantities{}
	for _, group := range w.groups {
		if group.image == nil || f.images[*group.image] == "" {
			return recipe.Fit{ImageUnusable: true}, nil
		}
		gpu, err := session.ConvertGPUSlots(group.slots, g.unit)
		if err != nil {
			return recipe.Fit{}, err
		}
		kernel := session.FitKernel{Demand: session.Quantities{}, Architecture: f.images[*group.image], Devices: gpu.Devices}
		for _, s := range gpu.Slots {
			q, err := number(s.Quantity)
			if err != nil {
				return recipe.Fit{}, err
			}
			kernel.Demand[s.SlotName] = q
		}
		if mem := kernel.Demand[session.SlotCudaMem]; device.ModelID != (devicemodelentity.DeviceModelID{}) &&
			(gpu.Devices > 0 || mem != nil && mem.Sign() > 0) {
			kernel.DeviceModelID = &device.ModelID
		}
		count := big.NewRat(int64(group.count)*int64(w.replicas), 1)
		for slot, q := range kernel.Demand {
			demand = session.SumQuantities(demand, session.Quantities{slot: new(big.Rat).Mul(q, count)})
		}
		// The limits count the memory of the whole devices, which the placement settles.
		if gpu.Devices > 0 {
			held := new(big.Rat).Mul(big.NewRat(int64(gpu.Devices), 1), big.NewRat(device.Memory, 1))
			demand = session.SumQuantities(demand, session.Quantities{session.SlotCudaMem: held.Mul(held, count)})
		}
		for range group.count {
			kernels = append(kernels, kernel)
		}
	}
	out := recipe.Fit{Placement: recipe.PlacementWait, Limit: f.limit(g, demand)}
	switch {
	case !session.FitsReplicas(session.Placement{Nodes: g.empty}, w.mode, 1, kernels):
		out.Placement = recipe.PlacementOverNode
	case session.FitsReplicas(session.Placement{Nodes: g.free}, w.mode, w.replicas, kernels):
		out.Placement = recipe.PlacementNow
	}
	return out, nil
}

// limit compares the demand with each policy that binds the group.
func (f suggestFacts) limit(g *groupFacts, demand session.Quantities) recipe.Limit {
	out := recipe.LimitWithin
	for _, bound := range g.policies {
		policy := f.policies[bound.id]
		scope := bound.scope
		if !bound.perGroup {
			scope = wholeScope + scope
		}
		for _, slot := range f.slotTypes {
			want := demand[slot]
			if want == nil || want.Sign() == 0 {
				continue
			}
			limit, listed := policy.limits[slot]
			if !listed && !policy.unlimited {
				limit = new(big.Rat)
			}
			if limit == nil {
				continue
			}
			if want.Cmp(limit) > 0 {
				return recipe.LimitOver
			}
			left := new(big.Rat).Set(limit)
			if used := g.used[scope][slot]; used != nil {
				left.Sub(left, used)
			}
			if want.Cmp(left) > 0 {
				out = recipe.LimitShort
			}
		}
	}
	return out
}

// sessionKind is the kind of the sessions the settings make.
func sessionKind(settings recipe.Settings) session.Kind {
	s, ok := settings.(*recipe.SessionSettings)
	switch {
	case !ok:
		return session.KindInference
	case s.SessionType == nil:
		return session.KindInteractive
	}
	return session.Kind(strings.ToLower(*s.SessionType))
}

// request makes the input of recipe.Suggest from the facts.
func (f suggestFacts) request(revision recipe.SavedRevision) (recipe.SuggestionRequest, error) {
	out := recipe.SuggestionRequest{Verified: map[recipe.SupportKey]bool{}, Fits: map[recipe.Combination]recipe.Fit{}}
	names := map[uuid.UUID]string{}
	for _, c := range revision.Configurations {
		names[c.ID.UUID()] = c.Name
		e := f.configurations[c.Name]
		out.Configurations = append(out.Configurations, recipe.SuggestionConfiguration{
			Name: c.Name, Order: c.Order, Condition: c.Condition, DeletedReferences: e.DeletedReferences,
			EmptyInputs: e.EmptyInputs, UnreadableInputs: f.unreadableInputs,
		})
	}
	for _, d := range revision.Supports {
		var model devicemodelentity.DeviceModelID
		if d.DeviceModelID != nil {
			model = *d.DeviceModelID
		}
		switch {
		case d.Status == recipe.StatusUnsupported && d.DeviceModelID != nil:
			u := recipe.UnsupportedDevice{DeviceModelID: model}
			if d.Reason != nil {
				u.Reason = *d.Reason
			}
			out.Unsupported = append(out.Unsupported, u)
		case d.Status == recipe.StatusVerified && d.ConfigurationID != nil:
			out.Verified[recipe.SupportKey{Configuration: names[d.ConfigurationID.UUID()], DeviceModelID: model}] = true
		}
	}
	for _, g := range f.groups {
		group := recipe.SuggestionGroup{ID: g.id, Name: g.name, Devices: g.devices}
		for _, c := range out.Configurations {
			if !session.AllowsKind(g.allowed, sessionKind(f.configurations[c.Name].Settings)) {
				group.Refused = append(group.Refused, c.Name)
				continue
			}
			// A deleted reference excludes the configuration by itself.
			if len(c.DeletedReferences) > 0 {
				continue
			}
			w := f.workload(f.configurations[c.Name].Settings, g)
			devices := g.devices
			if c.Condition.Type == recipe.ConditionCPU {
				devices = []recipe.SuggestionDevice{{}}
			}
			for _, d := range devices {
				fit, err := f.fit(w, g, d)
				if err != nil {
					return out, err
				}
				out.Fits[recipe.Combination{ResourceGroupID: g.id, Configuration: c.Name, DeviceModelID: d.ModelID}] = fit
			}
		}
		out.Groups = append(out.Groups, group)
	}
	return out, nil
}
