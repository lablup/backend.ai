package session

import "slices"

// FitsReplicas reports whether every replica of a cluster of the kernels has a place at once,
// with the rule of Fit. The kernels of a single-node replica go on one node together and those
// of a multi-node one each on any node; the replicas may be on different nodes. It changes no
// node of p.
func FitsReplicas(p Placement, mode ClusterMode, replicas int32, kernels []FitKernel) bool {
	p.Nodes = slices.Clone(p.Nodes)
	units := [][]FitKernel{kernels}
	if mode == MultiNode {
		units = units[:0]
		for _, k := range kernels {
			units = append(units, []FitKernel{k})
		}
	}
	for range replicas {
		for _, unit := range units {
			var archs []string
			for _, k := range unit {
				if !slices.Contains(archs, k.Architecture) {
					archs = append(archs, k.Architecture)
				}
			}
			req := request(unit, archs, false)
			n, ok := p.Pick(req)
			if !ok {
				return false
			}
			p.Reserve(n.ID, req, n.Placed)
		}
	}
	return true
}
