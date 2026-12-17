package kubernetes

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/labels"

	"github.com/lablup/backend.ai/internal/domain/agent"
)

// milliPerCore is the milli-CPUs of a core.
const milliPerCore = 1000

// Nodes returns one report per Ready, schedulable node of the dedicated pool, named
// `<environment name>_<node name>`. The capacities are the allocatable CPU (cores) and memory
// (bytes) of the node and the devices of the DRA ResourceSlices of the GPU driver on it. It
// fails with an error to retry until the cache is synchronized.
func (r *Runtime) Nodes(_ context.Context) ([]agent.Report, error) {
	l, err := r.cache.view()
	if err != nil {
		return nil, err
	}
	nodes, err := l.nodes.List(labels.SelectorFromSet(labels.Set{r.opts.NodePoolLabel: r.opts.NodePoolValue}))
	if err != nil {
		return nil, fmt.Errorf("list the nodes: %w", err)
	}
	gpus, err := r.gpuCounts(l)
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
		out = append(out, agent.Report{
			Name: r.opts.EnvironmentName + "_" + n.Name, ObservedAt: now, Status: agent.StatusAlive,
			ResourceGroup: r.opts.ResourceGroup, Architecture: backendArch(n.Status.NodeInfo.Architecture), Version: n.Status.NodeInfo.KubeletVersion,
			Capacities: []agent.Capacity{
				{SlotName: slotCPU, Capacity: strconv.FormatFloat(float64(cpu.MilliValue())/milliPerCore, 'f', -1, 64)},
				{SlotName: slotMem, Capacity: strconv.FormatInt(mem.Value(), 10)},
				{SlotName: r.opts.GPUSlot, Capacity: strconv.Itoa(gpus[n.Name])},
			},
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

// gpuCounts counts the devices of the ResourceSlices of the GPU driver by node.
func (r *Runtime) gpuCounts(l *listers) (map[string]int, error) {
	slicesOf, err := l.slices.List(labels.Everything())
	if err != nil {
		return nil, fmt.Errorf("list the resource slices: %w", err)
	}
	out := map[string]int{}
	for _, s := range slicesOf {
		if s.Spec.Driver == r.opts.GPUDriver && s.Spec.NodeName != nil {
			out[*s.Spec.NodeName] += len(s.Spec.Devices)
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
