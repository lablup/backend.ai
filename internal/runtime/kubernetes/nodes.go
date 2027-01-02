package kubernetes

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

// milliPerCore is the milli-CPUs of a core.
const milliPerCore = 1000

// unschedulableValue is the value of LabelUnschedulable.
const unschedulableValue = "true"

// Nodes returns one report per Ready, schedulable node that has the node label key, named
// `<environment name>_<node name>`, with the value of the label.
// The capacities are the allocatable CPU (cores) and memory
// (bytes) of the node and, for a node with GPUs, the GPU slot (cuda.mem): the sum of the memory of
// the devices of the DRA ResourceSlices of the GPU driver on it. A device without the memory
// capacity, or without the attributes of Options.GPUDeviceAttributes, is not counted, and a node
// with no device reports no GPU slot.
//
// Each report also lists every GPU of the node, of any memory, by the newest generation of its
// pool, with whether several claims can share it (allowMultipleAllocations). A pool whose newest generation lacks a slice is unknown and lists no device. It fails with an error to retry until the cache is
// synchronized.
func (r *Runtime) Nodes(_ context.Context) ([]agent.Report, error) {
	l, err := r.cache.view()
	if err != nil {
		return nil, err
	}
	nodes, err := l.nodes.List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the nodes: %w", err)
	}
	slicesOf, err := l.slices.List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the resource slices: %w", err)
	}
	gpuTotals := r.gpuMemoryTotals(slicesOf)
	lists, err := r.deviceLists(slicesOf)
	if err != nil {
		return nil, err
	}
	now := r.opts.Now()
	var out []agent.Report
	for _, n := range nodes {
		value, labeled := n.Labels[r.opts.NodeLabelKey]
		if !labeled || n.Spec.Unschedulable || !nodeReady(n) {
			continue
		}
		cpu, mem := n.Status.Allocatable[corev1.ResourceCPU], n.Status.Allocatable[corev1.ResourceMemory]
		caps := []agent.Capacity{
			{SlotName: slotCPU, Capacity: strconv.FormatFloat(float64(cpu.MilliValue())/milliPerCore, 'f', -1, 64)},
			{SlotName: slotMem, Capacity: strconv.FormatInt(mem.Value(), 10)},
		}
		if total, ok := gpuTotals[n.Name]; ok {
			caps = append(caps, agent.Capacity{SlotName: r.opts.GPUSlot, Capacity: total.String()})
		}
		devices := lists[n.Name]
		if devices == nil {
			devices = &agent.DeviceList{}
		}
		out = append(out, agent.Report{
			Name: r.opts.EnvironmentName + "_" + n.Name, ObservedAt: now, Status: agent.StatusAlive,
			ResourceGroup: r.opts.ResourceGroup, Architecture: BackendArch(n.Status.NodeInfo.Architecture), Version: n.Status.NodeInfo.KubeletVersion,
			Capacities: caps, DeviceList: devices, NodeLabelValue: &value,
		})
	}
	slices.SortFunc(out, func(a, b agent.Report) int {
		switch {
		case a.Name < b.Name:
			return -1
		case a.Name > b.Name:
			return 1
		}
		return 0
	})
	return out, nil
}

// nodeLabelPatch is the merge patch of the labels of a Node.
type nodeLabelPatch struct {
	Metadata struct {
		// A nil value removes the label.
		Labels map[string]*string `json:"labels"`
	} `json:"metadata"`
}

// LabelNode sets the labels LabelAgent and LabelResourceGroup of the node of the agent, and
// LabelUnschedulable when the agent takes no new work, which it removes otherwise. It writes
// nothing when the cached Node is so already, and nothing for an agent that is not a node of the
// cluster or whose node is gone. It fails with an error to retry until the cache is synchronized.
func (r *Runtime) LabelNode(ctx context.Context, of agent.NodeLabels) error {
	if r.opts.Directory == nil {
		return nil
	}
	l, err := r.cache.view()
	if err != nil {
		return err
	}
	name, ok, err := r.opts.Directory.NodeName(ctx, of.AgentID)
	if err != nil {
		return fmt.Errorf("find the node of the agent %s: %w", of.AgentID, err)
	}
	if !ok {
		return nil
	}
	node, err := l.nodes.Get(name)
	if err != nil {
		return ignoreNotFound(err)
	}
	id, group := of.AgentID.String(), of.ResourceGroupID.String()
	var unschedulable *string
	if !of.Schedulable {
		value := unschedulableValue
		unschedulable = &value
	}
	current, marked := node.Labels[LabelUnschedulable]
	markedAsWanted := marked == (unschedulable != nil) && (!marked || current == *unschedulable)
	if node.Labels[LabelAgent] == id && node.Labels[LabelResourceGroup] == group && markedAsWanted {
		return nil
	}
	var body nodeLabelPatch
	body.Metadata.Labels = map[string]*string{LabelAgent: &id, LabelResourceGroup: &group, LabelUnschedulable: unschedulable}
	patch, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode the patch of the node: %w", err)
	}
	release, err := r.limit.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	if _, err := r.client.CoreV1().Nodes().Patch(ctx, name, types.MergePatchType, patch, metav1.PatchOptions{}); err != nil {
		return classify(err)
	}
	return nil
}

// gpuMemoryTotals sums the memory in bytes of the devices of the ResourceSlices of the GPU driver
// by node. A device that publishes no memory capacity or lacks an attribute of
// GPUDeviceAttributes is left out.
func (r *Runtime) gpuMemoryTotals(slicesOf []*resourcev1.ResourceSlice) map[string]*big.Int {
	out := map[string]*big.Int{}
	for _, s := range slicesOf {
		if s.Spec.Driver != r.opts.GPUDriver || s.Spec.NodeName == nil {
			continue
		}
		for _, d := range s.Spec.Devices {
			memory, ok := r.gpuMemory(d)
			if !ok {
				continue
			}
			total := out[*s.Spec.NodeName]
			if total == nil {
				total = new(big.Int)
				out[*s.Spec.NodeName] = total
			}
			total.Add(total, big.NewInt(memory))
		}
	}
	return out
}

// gpuMemory is the memory in bytes of a device that is a GPU with memory.
func (r *Runtime) gpuMemory(d resourcev1.Device) (int64, bool) {
	c, ok := lookup(r.opts, d.Capacity, r.opts.GPUMemoryCapacity)
	if !ok || c.Value.Sign() <= 0 || !r.isGPU(d) {
		return 0, false
	}
	return c.Value.Value(), true
}

func shareable(d resourcev1.Device) bool {
	return d.AllowMultipleAllocations != nil && *d.AllowMultipleAllocations
}

// devicePool is the newest generation of a pool: the slices seen of it, the number of slices it
// has and the nodes any generation of the pool names.
type devicePool struct {
	generation, seen, want int64
	nodes                  map[string]bool
}

// deviceLists lists the GPUs of each node, in the order of their pool and name, and the pools
// that are not known because their newest generation lacks a slice.
func (r *Runtime) deviceLists(slicesOf []*resourcev1.ResourceSlice) (map[string]*agent.DeviceList, error) {
	pools := map[string]*devicePool{}
	for _, s := range slicesOf {
		if s.Spec.Driver != r.opts.GPUDriver {
			continue
		}
		p := pools[s.Spec.Pool.Name]
		if p == nil {
			p = &devicePool{nodes: map[string]bool{}}
			pools[s.Spec.Pool.Name] = p
		}
		if s.Spec.Pool.Generation > p.generation {
			p.generation, p.seen = s.Spec.Pool.Generation, 0
		}
		if s.Spec.Pool.Generation == p.generation {
			p.seen, p.want = p.seen+1, s.Spec.Pool.ResourceSliceCount
		}
		if s.Spec.NodeName != nil {
			p.nodes[*s.Spec.NodeName] = true
		}
	}
	out := map[string]*agent.DeviceList{}
	listOf := func(node string) *agent.DeviceList {
		if out[node] == nil {
			out[node] = &agent.DeviceList{}
		}
		return out[node]
	}
	for name, p := range pools {
		if p.seen == p.want {
			continue
		}
		for node := range p.nodes {
			l := listOf(node)
			l.UnknownPools = append(l.UnknownPools, agent.DevicePool{Driver: r.opts.GPUDriver, Name: name})
		}
	}
	for _, s := range slicesOf {
		p := pools[s.Spec.Pool.Name]
		if s.Spec.Driver != r.opts.GPUDriver || s.Spec.NodeName == nil || s.Spec.Pool.Generation != p.generation || p.seen != p.want {
			continue
		}
		for _, d := range s.Spec.Devices {
			memory, ok := r.gpuMemory(d)
			if !ok {
				continue
			}
			attributes, err := json.Marshal(d.Attributes)
			if err != nil {
				return nil, fmt.Errorf("encode the attributes of the device %s: %w", d.Name, err)
			}
			if d.Attributes == nil {
				attributes = []byte("{}")
			}
			l := listOf(*s.Spec.NodeName)
			l.Devices = append(l.Devices, agent.Device{
				UUID: r.stringAttribute(d, r.opts.GPUUUIDAttribute), Driver: s.Spec.Driver, Pool: s.Spec.Pool.Name, Name: d.Name,
				Model: r.stringAttribute(d, r.opts.GPUModelAttribute), Generation: r.stringAttribute(d, r.opts.GPUGenerationAttribute),
				Memory: strconv.FormatInt(memory, 10), Shareable: shareable(d), Attributes: attributes,
			})
		}
	}
	for _, l := range out {
		slices.SortFunc(l.Devices, func(a, b agent.Device) int { return cmp.Or(cmp.Compare(a.Pool, b.Pool), cmp.Compare(a.Name, b.Name)) })
	}
	return out, nil
}

// stringAttribute is the string value of the attribute of a device, empty when it has none.
func (r *Runtime) stringAttribute(d resourcev1.Device, name string) string {
	if a, ok := lookup(r.opts, d.Attributes, name); ok && a.StringValue != nil {
		return *a.StringValue
	}
	return ""
}

// lookup reads a qualified name of a device: the key is `domain/name`, or only the name for a
// name of the domain of the driver.
func lookup[V any](o Options, m map[resourcev1.QualifiedName]V, name string) (V, bool) {
	d, n := o.qualify(name)
	if v, ok := m[resourcev1.QualifiedName(d+"/"+n)]; ok {
		return v, true
	}
	if d == o.GPUDriver {
		v, ok := m[resourcev1.QualifiedName(n)]
		return v, ok
	}
	var zero V
	return zero, false
}

// isGPU is true when the device has every attribute of Options.GPUDeviceAttributes.
func (r *Runtime) isGPU(d resourcev1.Device) bool {
	for name, want := range r.opts.GPUDeviceAttributes {
		a, ok := lookup(r.opts, d.Attributes, name)
		if !ok || a.StringValue == nil || *a.StringValue != want {
			return false
		}
	}
	return true
}

func nodeReady(n *corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}
