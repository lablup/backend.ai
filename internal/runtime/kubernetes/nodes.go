package kubernetes

import (
	"context"
	"fmt"
	"math/big"
	"slices"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	resourcev1 "k8s.io/api/resource/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

// milliPerCore is the milli-CPUs of a core.
const milliPerCore = 1000

// Nodes returns one report per Ready, schedulable node that has the node label key, named
// `<environment name>_<node name>`, with the value of the label.
// The capacities are the allocatable CPU (cores) and memory
// (bytes) of the node and, for a node with GPUs, the GPU slot (cuda.mem): the number of the devices
// of the DRA ResourceSlices of the GPU driver on it times the memory of the smallest one, which is
// what a session settles, with the number of devices, that memory and the number of devices that
// several claims can share (allowMultipleAllocations), which a memory share needs. A device without
// the memory capacity, or without the attributes of Options.GPUDeviceAttributes, is not counted, nor is one larger than the smallest device of the node (a request of whole devices selects devices of that memory),
// and a node with no device reports no GPU slot. It fails with an error to retry until the cache is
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
	gpus, err := r.gpuDevices(l)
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
		if g, ok := gpus[n.Name]; ok {
			caps = append(caps, agent.Capacity{
				SlotName: r.opts.GPUSlot, Capacity: new(big.Int).Mul(g.smallest, big.NewInt(int64(g.count))).String(),
				Devices: &agent.Devices{Count: g.count, Memory: g.smallest.String(), Shareable: g.shareable},
			})
		}
		out = append(out, agent.Report{
			Name: r.opts.EnvironmentName + "_" + n.Name, ObservedAt: now, Status: agent.StatusAlive,
			ResourceGroup: r.opts.ResourceGroup, Architecture: BackendArch(n.Status.NodeInfo.Architecture), Version: n.Status.NodeInfo.KubeletVersion,
			Capacities: caps, NodeLabelValue: &value,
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

// gpus is the GPUs of a node: the number of devices with memory, the number of them that several
// claims can share and the memory of the smallest one, in bytes.
type gpus struct {
	count     int32
	shareable int32
	smallest  *big.Int
}

// gpuDevice is a device of a node with its memory in bytes and whether several claims can share it.
type gpuDevice struct {
	memory    *big.Int
	shareable bool
}

// gpuDevices reads the devices of the ResourceSlices of the GPU driver by node. A device that
// publishes no memory capacity or lacks an attribute of GPUDeviceAttributes is left out. Only the
// devices of the smallest memory of a node count: a request of whole devices selects the devices of
// that memory, so the larger ones stay out of the capacity and the count.
func (r *Runtime) gpuDevices(l *listers) (map[string]gpus, error) {
	slicesOf, err := l.slices.List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the resource slices: %w", err)
	}
	byNode := map[string][]gpuDevice{}
	for _, s := range slicesOf {
		if s.Spec.Driver != r.opts.GPUDriver || s.Spec.NodeName == nil {
			continue
		}
		for _, d := range s.Spec.Devices {
			c, ok := lookup(r.opts, d.Capacity, r.opts.GPUMemoryCapacity)
			if !ok || c.Value.Sign() <= 0 || !r.isGPU(d) {
				continue
			}
			byNode[*s.Spec.NodeName] = append(byNode[*s.Spec.NodeName], gpuDevice{
				memory: big.NewInt(c.Value.Value()), shareable: d.AllowMultipleAllocations != nil && *d.AllowMultipleAllocations,
			})
		}
	}
	out := make(map[string]gpus, len(byNode))
	for node, devices := range byNode {
		g := gpus{smallest: devices[0].memory}
		for _, d := range devices {
			if d.memory.Cmp(g.smallest) < 0 {
				g.smallest = d.memory
			}
		}
		for _, d := range devices {
			if d.memory.Cmp(g.smallest) != 0 {
				continue
			}
			g.count++
			if d.shareable {
				g.shareable++
			}
		}
		out[node] = g
	}
	return out, nil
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
