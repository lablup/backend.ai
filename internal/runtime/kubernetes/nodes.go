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

// Nodes returns one report per Ready, schedulable node of the dedicated pool, named
// `<environment name>_<node name>`. The capacities are the allocatable CPU (cores) and memory
// (bytes) of the node and, for a node with GPUs, the GPU slot (cuda.mem): the sum of the memory
// of the devices of the DRA ResourceSlices of the GPU driver on it, with the number of devices
// and the memory of the smallest one. A device without the memory capacity is not counted, and a
// node with no device reports no GPU slot. It fails with an error to retry until the cache is
// synchronized.
func (r *Runtime) Nodes(_ context.Context) ([]agent.Report, error) {
	l, err := r.cache.view()
	if err != nil {
		return nil, err
	}
	nodes, err := l.nodes.List(labels.SelectorFromSet(labels.Set{r.opts.NodePoolLabel: r.opts.NodePoolValue}))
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
		if n.Spec.Unschedulable || !nodeReady(n) {
			continue
		}
		cpu, mem := n.Status.Allocatable[corev1.ResourceCPU], n.Status.Allocatable[corev1.ResourceMemory]
		caps := []agent.Capacity{
			{SlotName: slotCPU, Capacity: strconv.FormatFloat(float64(cpu.MilliValue())/milliPerCore, 'f', -1, 64)},
			{SlotName: slotMem, Capacity: strconv.FormatInt(mem.Value(), 10)},
		}
		if g, ok := gpus[n.Name]; ok {
			caps = append(caps, agent.Capacity{
				SlotName: r.opts.GPUSlot, Capacity: g.total.String(),
				Devices: &agent.Devices{Count: g.count, Memory: g.smallest.String()},
			})
		}
		out = append(out, agent.Report{
			Name: r.opts.EnvironmentName + "_" + n.Name, ObservedAt: now, Status: agent.StatusAlive,
			ResourceGroup: r.opts.ResourceGroup, Architecture: BackendArch(n.Status.NodeInfo.Architecture), Version: n.Status.NodeInfo.KubeletVersion,
			Capacities: caps,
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

// gpus is the GPUs of a node: the number of devices with memory, the sum of their memory and
// the memory of the smallest one, in bytes.
type gpus struct {
	count    int32
	total    *big.Int
	smallest *big.Int
}

// gpuDevices reads the devices of the ResourceSlices of the GPU driver by node. A device that
// publishes no memory capacity is left out.
func (r *Runtime) gpuDevices(l *listers) (map[string]gpus, error) {
	slicesOf, err := l.slices.List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the resource slices: %w", err)
	}
	out := map[string]gpus{}
	for _, s := range slicesOf {
		if s.Spec.Driver != r.opts.GPUDriver || s.Spec.NodeName == nil {
			continue
		}
		for _, d := range s.Spec.Devices {
			c, ok := d.Capacity[resourcev1.QualifiedName(r.opts.GPUMemoryCapacity)]
			if !ok || c.Value.Sign() <= 0 {
				continue
			}
			mem := big.NewInt(c.Value.Value())
			g, found := out[*s.Spec.NodeName]
			if !found {
				g = gpus{total: new(big.Int), smallest: mem}
			}
			g.count++
			g.total = new(big.Int).Add(g.total, mem)
			if mem.Cmp(g.smallest) < 0 {
				g.smallest = mem
			}
			out[*s.Spec.NodeName] = g
		}
	}
	return out, nil
}

func nodeReady(n *corev1.Node) bool {
	for _, c := range n.Status.Conditions {
		if c.Type == corev1.NodeReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}
