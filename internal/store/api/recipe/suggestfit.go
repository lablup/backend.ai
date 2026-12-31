package recipestore

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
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
	// written are the slots written for a deployment revision: each names an enabled slot, one of
	// quantity 0 too, save the GPU input, which the revision converts.
	written []session.SlotInput
}

// kernelGroup is count kernels of one image and request.
type kernelGroup struct {
	image *uuid.UUID
	slots []session.SlotInput
	// shmem is nil for that of no setting and no profile.
	shmem *int64
	count int32
	// main marks the main kernel group of a session and preopenPorts are its ports.
	main         bool
	preopenPorts []int32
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
	var slots []session.SlotInput
	for _, id := range g.profileIDs {
		if slots = f.profiles[id].Slots; len(slots) > 0 {
			break
		}
	}
	var shmem *int64
	for _, id := range g.profileIDs {
		if shmem = f.profiles[id].Shmem; shmem != nil {
			break
		}
	}
	switch s := settings.(type) {
	case *recipe.SessionSettings:
		var image *uuid.UUID
		for _, id := range g.profileIDs {
			if p := f.profiles[id]; p.ImageID != nil {
				image = new(p.ImageID.UUID())
				break
			}
		}
		for _, id := range g.profileIDs {
			if m := f.profiles[id].ClusterMode; m != nil {
				out.mode = *m
				break
			}
		}
		out.mode = modeOf(s.ClusterMode, out.mode)
		add := func(v recipe.GroupValues, count int32, main bool) {
			group := kernelGroup{
				image: imageOf(v.ImageID), slots: slotsOf(v.Resources), shmem: shmem, count: count,
				main: main, preopenPorts: v.PreopenPorts,
			}
			if v.Shmem != nil {
				if n, err := resourceopts.ParseSize(v.Shmem.Expr); err == nil {
					group.shmem = &n
				}
			}
			if group.image == nil {
				group.image = image
			}
			if len(group.slots) == 0 {
				group.slots = slots
			}
			out.groups = append(out.groups, group)
		}
		if len(s.KernelGroups) == 0 {
			add(s.GroupValues, valueOr(s.ClusterSize, 1), true)
		}
		for _, k := range s.KernelGroups {
			add(k.GroupValues, valueOr(k.ReplicaCount, 1), k.Role == session.MainRole)
		}
	case *recipe.DeploymentSettings:
		written = s.ReplicaCount
		var values recipe.RevisionValues
		if r := s.InitialRevision; r != nil {
			values = r.RevisionValues
		}
		out.revision(values, kernelGroup{slots: slots, shmem: shmem})
	case *recipe.ModelDeploymentSettings:
		written = s.ReplicaCount
		var values recipe.RevisionValues
		if r := s.InitialRevision; r != nil {
			values = r.RevisionValues
		}
		out.revision(values, kernelGroup{slots: slots, shmem: shmem})
	}
	switch {
	case f.target.replicas != nil:
		out.replicas = *f.target.replicas
	case written != nil:
		out.replicas = max(*written, 1)
	}
	return out
}

// revision takes the values of the initial revision. Of what a suggestion computes with, a
// replica session of the worker takes the slots and the shared memory from the session profiles:
// not the image, and the cluster mode is that of the revision.
func (w *workload) revision(r recipe.RevisionValues, profile kernelGroup) {
	w.mode = modeOf(r.ClusterMode, w.mode)
	w.written = slotsOf(r.ResourceSlots)
	group := kernelGroup{image: imageOf(r.ImageID), slots: w.written, shmem: profile.shmem, count: valueOr(r.ClusterSize, 1)}
	if len(group.slots) == 0 {
		group.slots = profile.slots
	}
	if n, err := resourceopts.Shmem(r.ResourceOpts); err == nil && n != nil {
		group.shmem = n
	}
	w.groups = []kernelGroup{group}
}

// convert is the GPU conversion the start applies to the slots of a kernel group: that of the
// revision write for the slots written for a deployment, which keeps cuda.mem 0 where every
// slot is a GPU of 0, else that of the session create.
func (w workload) convert(slots []session.SlotInput, unit int64) (session.GPUInput, error) {
	if len(w.written) > 0 {
		return deployment.ConvertRevisionSlots(errcode.Create, deployment.SlotLayers{Request: w.written}, unit)
	}
	return session.ConvertGPUSlots(slots, unit)
}

// size is the number of kernels of one replica.
func (w workload) size() int64 {
	var n int64
	for _, g := range w.groups {
		n += int64(g.count)
	}
	return n
}

// fitQuery asks how the workload fits the group on the device.
type fitQuery struct {
	workload workload
	group    *groupFacts
	// device is zero for a CPU configuration.
	device recipe.SuggestionDevice
	// place is false for a combination that is excluded already.
	place bool
	key   recipe.Combination
}

// refusal is why no create takes the request of a kernel group, empty when one takes each: it
// has an image, which no input can give, it asks for slots, for the GPU in one way, for enabled
// ones only and for each required one above 0, and its shared memory is smaller than its memory. A
// create fails on the others whatever the free quantities are.
func (f suggestFacts) refusal(w workload, unit int64) string {
	for _, s := range w.written {
		if !resourceopts.IsGPUSlot(s.SlotName) && !slices.Contains(f.slotTypes, s.SlotName) {
			return "the resource slot " + s.SlotName + " is not enabled"
		}
	}
	for _, group := range w.groups {
		if group.image == nil {
			return reasonNoImage
		}
		if len(group.slots) == 0 {
			return "no resource is requested"
		}
		gpu, err := w.convert(group.slots, unit)
		if err != nil {
			return "the request of the GPU is not one a create takes"
		}
		// A profile may ask for the memory and the devices of a GPU at once.
		if !session.ShmemFits(group.shmem, gpu.Slots) {
			return "the shared memory is not smaller than the memory"
		}
		named := make(map[string]bool, len(gpu.Slots))
		for _, s := range gpu.Slots {
			if !slices.Contains(f.slotTypes, s.SlotName) {
				return "the resource slot " + s.SlotName + " is not enabled"
			}
			named[s.SlotName] = true
		}
		if why := resourceopts.RequiredSlotRefusal(f.requiredSlots, gpu.Slots, gpu.Devices); why != "" {
			return why
		}
		for _, required := range f.requiredSlots {
			if !named[required] {
				return "the resource slot " + required + " is required"
			}
		}
	}
	return ""
}

// gpuKernel reports whether a kernel of the converted request holds a GPU.
func gpuKernel(gpu session.GPUInput) bool {
	if gpu.Devices > 0 {
		return true
	}
	return slices.ContainsFunc(gpu.Slots, func(s session.SlotInput) bool {
		v, err := number(s.Quantity)
		return s.SlotName == session.SlotCudaMem && err == nil && v.Sign() > 0
	})
}

// overSize reports whether a session cannot hold the kernels: more than a session has at most, or
// than a resource policy allows.
func (f suggestFacts) overSize(g *groupFacts, kernels int64) bool {
	if kernels > session.MaxClusterSize {
		return true
	}
	for _, bound := range g.policies {
		if m := f.policies[bound.id].maxContainers; m != nil && kernels > int64(*m) {
			return true
		}
	}
	return false
}

// imagesUsable reports whether the caller can use each image there is.
func (f suggestFacts) imagesUsable(w workload) bool {
	return !slices.ContainsFunc(w.groups, func(g kernelGroup) bool { return g.image != nil && f.images[*g.image] == "" })
}

// fit computes how the workload fits. The slots of its groups have to be startable.
func (f suggestFacts) fit(q fitQuery) (recipe.Fit, error) {
	w, g := q.workload, q.group
	// A larger session is never created, and its kernels are not laid out here.
	if f.overSize(g, w.size()) {
		return recipe.Fit{Limit: recipe.LimitOver}, nil
	}
	var kernels []session.FitKernel
	var distinct []session.FitKernel
	demand := session.Quantities{}
	for _, group := range w.groups {
		gpu, err := session.ConvertGPUSlots(group.slots, g.unit)
		if err != nil {
			return recipe.Fit{}, err
		}
		kernel := session.FitKernel{Demand: session.Quantities{}, Architecture: f.images[*group.image], Devices: gpu.Devices}
		for _, s := range gpu.Slots {
			v, err := number(s.Quantity)
			if err != nil {
				return recipe.Fit{}, err
			}
			kernel.Demand[s.SlotName] = v
		}
		if q.device.ModelID != (devicemodelentity.DeviceModelID{}) && gpuKernel(gpu) {
			kernel.DeviceModelID = &q.device.ModelID
		}
		count := big.NewRat(int64(group.count)*int64(w.replicas), 1)
		for slot, v := range kernel.Demand {
			demand = session.SumQuantities(demand, session.Quantities{slot: new(big.Rat).Mul(v, count)})
		}
		// The limits count the memory of the whole devices, which the placement settles.
		if gpu.Devices > 0 {
			held := new(big.Rat).Mul(big.NewRat(int64(gpu.Devices), 1), big.NewRat(q.device.Memory, 1))
			demand = session.SumQuantities(demand, session.Quantities{session.SlotCudaMem: held.Mul(held, count)})
		}
		distinct = append(distinct, kernel)
		for range group.count {
			kernels = append(kernels, kernel)
		}
	}
	out := recipe.Fit{Limit: f.limit(g, demand, w.replicas)}
	if !q.place || out.Limit == recipe.LimitOver {
		return out, nil
	}
	if !fitsOneNode(g.empty, w.mode, distinct, kernels) {
		out.Placement = recipe.PlacementOverNode
		return out, nil
	}
	// place computes later whether it starts now.
	out.Placement = recipe.PlacementWait
	f.starts[q.key] = func() bool {
		return f.spend(int64(w.replicas)*int64(len(kernels)), len(g.free)) &&
			session.FitsReplicas(session.Placement{Nodes: g.free}, w.mode, w.replicas, kernels)
	}
	return out, nil
}

// place computes which combinations start now. It takes them in the order of the suggestions,
// whether they start now aside, so the bound of the request goes to the first ones.
func (f suggestFacts) place(ctx context.Context, request recipe.SuggestionRequest) error {
	// Every placement still waits, so this order does not depend on the free quantities.
	waiting, err := recipe.Suggest(request)
	if err != nil {
		return err
	}
	for _, s := range waiting.Suggested {
		now, ok := f.starts[s.Combination]
		if !ok {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if now() {
			fit := request.Fits[s.Combination]
			fit.Placement = recipe.PlacementNow
			request.Fits[s.Combination] = fit
		}
	}
	return nil
}

// spend takes the placement of the kernels on the nodes off what the request has left. Each
// kernel looks at every node, so past the bound a combination is told as waiting.
func (f suggestFacts) spend(kernels int64, nodes int) bool {
	cost := int64(max(nodes, 1))
	// The division keeps the product from overflowing.
	if kernels > *f.placements/cost {
		return false
	}
	*f.placements -= kernels * cost
	return true
}

// fitsOneNode reports whether what has to be on one node fits an empty one: all the kernels of a
// single-node replica, and each kernel of a multi-node one by itself. With no node of the
// architecture to compare with, nothing is over a node: the session waits for one.
func fitsOneNode(empty []session.PlacementNode, mode session.ClusterMode, distinct, kernels []session.FitKernel) bool {
	nodes := session.Placement{Nodes: empty}
	fits := func(unit []session.FitKernel) bool {
		var archs []string
		for _, k := range unit {
			archs = append(archs, k.Architecture)
		}
		return len(nodes.Eligible(session.PlacementRequest{Architectures: archs})) == 0 ||
			session.FitsReplicas(nodes, mode, 1, unit)
	}
	if mode != session.MultiNode {
		return fits(kernels)
	}
	return !slices.ContainsFunc(distinct, func(k session.FitKernel) bool { return !fits([]session.FitKernel{k}) })
}

// limit compares the demand, and the sessions that hold it, with each policy that binds the
// group.
func (f suggestFacts) limit(g *groupFacts, demand session.Quantities, sessions int32) recipe.Limit {
	out := recipe.LimitWithin
	for _, bound := range g.policies {
		policy := f.policies[bound.id]
		scope := bound.scope
		if !bound.perGroup {
			scope = wholeScope + scope
		}
		if m := policy.maxSessions; m != nil {
			if sessions > *m {
				return recipe.LimitOver
			}
			if g.sessions[scope]+int64(sessions) > int64(*m) {
				out = recipe.LimitShort
			}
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
func (f suggestFacts) request(ctx context.Context, revision recipe.SavedRevision) (recipe.SuggestionRequest, error) {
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
		group := recipe.SuggestionGroup{ID: g.id, Name: g.name, Default: g.isDefault, Devices: g.devices}
		for _, c := range out.Configurations {
			refused, err := f.fits(ctx, &out, g, c)
			if err != nil {
				return out, err
			}
			if refused != "" {
				group.Refused = append(group.Refused, c.Name)
				if why := f.unmerged[c.Name]; why != "" {
					*f.refused = append(*f.refused, recipe.Refusal{Configuration: c.Name, ResourceGroupID: g.id, Reason: why})
				} else if refused != reasonUnnamed {
					*f.refused = append(*f.refused, recipe.Refusal{Configuration: c.Name, ResourceGroupID: g.id, Reason: refused})
				}
			}
		}
		out.Groups = append(out.Groups, group)
	}
	return out, f.place(ctx, out)
}

// The reasons of a configuration a group does not take that are told apart.
const (
	reasonNoImage = "no image"
	// reasonUnnamed is a configuration the request does not name, which is not told.
	reasonUnnamed = "not named"
)

// fits puts the fit of the configuration on each device of the group into the request. It
// returns why the group does not take the configuration, empty when it does: not its session
// type, or slots no create takes.
func (f suggestFacts) fits(ctx context.Context, out *recipe.SuggestionRequest, g *groupFacts, c recipe.SuggestionConfiguration) (string, error) {
	if why, ok := f.unmerged[c.Name]; ok {
		return cmp.Or(why, reasonUnnamed), nil
	}
	settings := f.configurations[c.Name].Settings
	if kind := sessionKind(settings); !session.AllowsKind(g.allowed, kind) {
		return "the resource group does not allow the session type " + string(kind), nil
	}
	if why := f.createRefusal(f.configurations[c.Name]); why != "" {
		return why, nil
	}
	// A deleted reference excludes the configuration by itself.
	if len(c.DeletedReferences) > 0 {
		return "", nil
	}
	w := f.workload(settings, g)
	usable := f.imagesUsable(w)
	// So does an unusable image. A group with no image is not startable either way.
	missing := slices.ContainsFunc(w.groups, func(g kernelGroup) bool { return g.image == nil })
	if missing {
		return reasonNoImage, nil
	}
	if fields := f.unfillable[c.Name]; len(fields) > 0 {
		return "required values are missing: " + strings.Join(fields, ", "), nil
	}
	if usable {
		if why := cmp.Or(f.refusal(w, g.unit), f.appRefusal(settings, w)); why != "" {
			return why, nil
		}
		gpus := make([]bool, len(w.groups))
		for i, group := range w.groups {
			gpu, err := session.ConvertGPUSlots(group.slots, g.unit)
			if err != nil {
				return "", err
			}
			gpus[i] = gpuKernel(gpu)
		}
		if why := recipe.DeviceMismatch(c.Condition, gpus); why != "" {
			return why, nil
		}
		f.gpuKernels[recipe.Combination{ResourceGroupID: g.id, Configuration: c.Name}] = gpus
	}
	devices := g.devices
	if c.Condition.Type == recipe.ConditionCPU {
		devices = []recipe.SuggestionDevice{{}}
	}
	for _, d := range devices {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		key := recipe.Combination{ResourceGroupID: g.id, Configuration: c.Name, DeviceModelID: d.ModelID}
		if !usable {
			out.Fits[key] = recipe.Fit{ImageUnusable: true}
			continue
		}
		excluded := false
		if c.Condition.Type != recipe.ConditionCPU {
			var err error
			if excluded, err = out.DeviceExcludes(c, d); err != nil {
				return "", err
			}
		}
		fit, err := f.fit(fitQuery{workload: w, group: g, device: d, place: !excluded, key: key})
		if err != nil {
			return "", err
		}
		out.Fits[key] = fit
	}
	return "", nil
}
