package executionenvironment

import "strings"

// The label that selects the nodes of a Kubernetes cluster when its registration names none. The
// Kubernetes runtime has the same defaults, and so does migration 0094.
const (
	DefaultNodeLabelKey   = "backend.ai/node-pool"
	DefaultNodeLabelValue = "kernel"
)

// NodeLabel is one label of the nodes of a cluster.
type NodeLabel struct {
	Key   string
	Value string
}

// NodeLabel returns the label the node pool label selects, read as the worker reads
// it: split at the first `=`, an empty side being the default. It returns false for a kind without
// node labels.
func (k Kind) NodeLabel(poolLabel *string) (NodeLabel, bool) {
	switch k {
	case KindFake:
		return NodeLabel{}, false
	case KindKubernetes:
	}
	var l NodeLabel
	if poolLabel != nil {
		l.Key, l.Value, _ = strings.Cut(*poolLabel, "=")
	}
	if l.Key == "" {
		l.Key = DefaultNodeLabelKey
	}
	if l.Value == "" {
		l.Value = DefaultNodeLabelValue
	}
	return l, true
}
