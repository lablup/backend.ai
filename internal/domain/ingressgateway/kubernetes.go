package ingressgateway

import (
	"fmt"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// maxLabelLength is the length limit of a DNS label, which a namespace is one of.
	maxLabelLength = 63
	// maxGatewayNameLength is the length limit of a Kubernetes object name (a DNS subdomain).
	maxGatewayNameLength = 253
)

// Gateway is the Gateway the install made for a KindKubernetes ingress gateway: the columns
// `ingress_gateways.gateway_namespace` and `ingress_gateways.gateway_name`.
type Gateway struct {
	Namespace string
	Name      string
}

// Validate is the invalid input of a namespace that is not a DNS label or a name that is not a
// DNS subdomain.
func (g Gateway) Validate(op errcode.Operation) error {
	if !isDNSLabel(g.Namespace) {
		return invalid(op, fmt.Sprintf("the Gateway namespace is not a DNS label of 1 to %d characters", maxLabelLength))
	}
	if len(g.Name) > maxGatewayNameLength {
		return invalid(op, fmt.Sprintf("the Gateway name is over %d characters", maxGatewayNameLength))
	}
	for label := range strings.SplitSeq(g.Name, ".") {
		if !isDNSLabel(label) {
			return invalid(op, fmt.Sprintf("the Gateway name is not a DNS subdomain of labels of 1 to %d characters", maxLabelLength))
		}
	}
	return nil
}

// isDNSLabel reports whether s is 1 to maxLabelLength lower case letters, digits and `-`,
// starting and ending with a letter or a digit.
func isDNSLabel(s string) bool {
	if s == "" || len(s) > maxLabelLength || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	})
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}
