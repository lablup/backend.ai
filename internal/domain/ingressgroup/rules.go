package ingressgroup

import (
	"fmt"
	"net/netip"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// MaxNameLength is the length limit of a name in characters, the size of the
	// `ingress_groups.name` column.
	MaxNameLength = 64
	// MaxWildcardDomainLength is the length limit of a wildcard domain, the size of the
	// `ingress_groups.wildcard_domain` column: 253 of a DNS name less a label of 63 and its dot.
	MaxWildcardDomainLength = 189
	// MaxPoolPorts is the number of ports of a pool at most, the listeners one Gateway takes.
	MaxPoolPorts = 64
	// MaxAllowedClientIPs is the number of client networks of a group at most.
	MaxAllowedClientIPs = 100

	maxLabelLength = 63
	maxPort        = 65535
	// httpsDefaultPort is the port of an HTTP app that names none, which HTTPS listens on.
	httpsDefaultPort = 443
)

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// CheckName is the invalid input of a name that is not 1 to MaxNameLength characters.
func CheckName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	return nil
}

// CheckPurpose is the invalid input of a purpose that is not one of the Purpose values.
func CheckPurpose(op errcode.Operation, p Purpose) error {
	switch p {
	case PurposePublic, PurposeAuthenticated:
		return nil
	}
	return invalid(op, fmt.Sprintf("%q is not a purpose of an ingress group", p))
}

// CheckNetwork is the invalid input of a network that is not one of the Network values.
func CheckNetwork(op errcode.Operation, n Network) error {
	switch n {
	case NetworkExternal, NetworkInternal:
		return nil
	}
	return invalid(op, fmt.Sprintf("%q is not a network of an ingress group", n))
}

// CheckWildcardDomain is the invalid input of a domain that is not a DNS name of two or more
// labels of lower case letters, digits and `-`, of at most MaxWildcardDomainLength characters.
func CheckWildcardDomain(op errcode.Operation, domain string) error {
	labels := strings.Split(domain, ".")
	if len(domain) > MaxWildcardDomainLength || len(labels) < 2 {
		return invalid(op, fmt.Sprintf("wildcard domain is not a DNS name of two or more labels and at most %d characters", MaxWildcardDomainLength))
	}
	for _, label := range labels {
		if !isLabel(label) {
			return invalid(op, "wildcard domain has a label that is not 1 to 63 lower case letters, digits and `-`, starting and ending with a letter or a digit")
		}
	}
	return nil
}

func isLabel(s string) bool {
	if s == "" || len(s) > maxLabelLength || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
	})
}

// CheckPortPool is the invalid input of a pool of more than MaxPoolPorts ports, a port outside
// 1 to 65535, a port named twice, and 443 as a TCP port.
func CheckPortPool(op errcode.Operation, pool PortPool) error {
	if n := len(pool.HTTPS) + len(pool.TCP); n > MaxPoolPorts {
		return invalid(op, fmt.Sprintf("%d ports, over the limit %d", n, MaxPoolPorts))
	}
	seen := make(map[int]struct{}, len(pool.HTTPS)+len(pool.TCP))
	for _, ports := range [][]int{pool.HTTPS, pool.TCP} {
		for _, port := range ports {
			if port < 1 || port > maxPort {
				return invalid(op, fmt.Sprintf("port %d is not 1 to %d", port, maxPort))
			}
			if _, ok := seen[port]; ok {
				return invalid(op, fmt.Sprintf("port %d is named twice", port))
			}
			seen[port] = struct{}{}
		}
	}
	for _, port := range pool.TCP {
		if port == httpsDefaultPort {
			return invalid(op, "port 443 is the default port of HTTP apps and cannot be a TCP port")
		}
	}
	return nil
}

// CheckAllowedClientIPs is the invalid input of more than MaxAllowedClientIPs networks, a zero
// network, one with bits set after its prefix (a `cidr` column refuses them) and one named twice.
func CheckAllowedClientIPs(op errcode.Operation, prefixes []netip.Prefix) error {
	if len(prefixes) > MaxAllowedClientIPs {
		return invalid(op, fmt.Sprintf("%d client networks, over the limit %d", len(prefixes), MaxAllowedClientIPs))
	}
	seen := make(map[netip.Prefix]struct{}, len(prefixes))
	for _, p := range prefixes {
		if !p.IsValid() || p != p.Masked() {
			return invalid(op, fmt.Sprintf("%s is not a network address with a prefix length", p))
		}
		if _, ok := seen[p]; ok {
			return invalid(op, fmt.Sprintf("%s is named twice", p))
		}
		seen[p] = struct{}{}
	}
	return nil
}
