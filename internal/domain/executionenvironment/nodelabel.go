package executionenvironment

import (
	"regexp"
	"strings"
)

// The label key of a Kubernetes cluster when its registration names none, and the value of the
// kernel nodes of the dedicated pool. The Kubernetes runtime has the same defaults, and so do
// migrations 0094 and 0096.
const (
	DefaultNodeLabelKey   = "backend.ai/node-pool"
	DefaultNodeLabelValue = "kernel"
)

// LabelKey returns the node label key of a cluster of the kind when its registration names key,
// nil for none. It returns false for a kind without node labels.
func (k Kind) LabelKey(key *string) (string, bool) {
	switch k {
	case KindFake:
		return "", false
	case KindKubernetes:
	}
	if key == nil {
		return DefaultNodeLabelKey, true
	}
	return *key, true
}

// IsNodeLabelKey reports whether s is a Kubernetes label key: a name of 1 to 63 letters, digits,
// dots, underscores and hyphens, starting and ending with a letter or digit, with an optional DNS
// subdomain prefix of at most 253 characters and a slash.
func IsNodeLabelKey(s string) bool {
	name := s
	if prefix, rest, found := strings.Cut(s, "/"); found {
		if len(prefix) > 253 || !regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`).MatchString(prefix) {
			return false
		}
		name = rest
	}
	return regexp.MustCompile(`^[A-Za-z0-9]([-A-Za-z0-9_.]{0,61}[A-Za-z0-9])?$`).MatchString(name)
}
