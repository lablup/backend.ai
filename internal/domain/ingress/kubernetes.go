package ingress

import (
	"fmt"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// maxNamespaceLength is the length limit of a Kubernetes namespace (a DNS label).
	maxNamespaceLength = 63
	// maxGatewayNameLength is the length limit of a Kubernetes object name (a DNS subdomain).
	maxGatewayNameLength = 253
)

// KubernetesSettings is the settings of a KindKubernetes ingress: the Gateway the install made.
// The DB index `uq_ingresses_gateway` keeps a Gateway of a cluster to one ingress.
type KubernetesSettings struct {
	GatewayNamespace string `json:"gateway_namespace" description:"namespace of the Gateway"`
	GatewayName      string `json:"gateway_name" description:"name of the Gateway"`
}

// Validate is the invalid input of a namespace that is not a DNS label or a name that is not a
// DNS subdomain.
func (s KubernetesSettings) Validate(op errcode.Operation) error {
	if len(s.GatewayNamespace) > maxNamespaceLength || !isDNSLabel(s.GatewayNamespace) {
		return invalid(op, fmt.Sprintf("gateway_namespace is not a DNS label of 1 to %d characters", maxNamespaceLength))
	}
	if len(s.GatewayName) > maxGatewayNameLength {
		return invalid(op, fmt.Sprintf("gateway_name is over %d characters", maxGatewayNameLength))
	}
	for _, part := range strings.Split(s.GatewayName, ".") {
		if !isDNSLabel(part) {
			return invalid(op, "gateway_name is not a DNS subdomain")
		}
	}
	return nil
}

// isDNSLabel reports whether s is lower case letters, digits and `-`, starting and ending with
// a letter or a digit.
func isDNSLabel(s string) bool {
	if s == "" || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	})
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
