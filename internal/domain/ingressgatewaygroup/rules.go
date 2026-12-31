package ingressgatewaygroup

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// MaxNameLength is the length limit of a name in characters, the size of the
	// `ingress_gateway_groups.name` column.
	MaxNameLength = 64
	// MaxWildcardDomainLength is the length limit of a wildcard domain, the size of the
	// `ingress_gateway_groups.wildcard_domain` column: 253 of a DNS name less a label of 63 and its dot.
	MaxWildcardDomainLength = 189
	// MaxListeners is the number of listeners one Gateway takes: one for each port of a pool,
	// and the one of port 443 when the pool does not name it.
	MaxListeners = 64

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
	return invalid(op, fmt.Sprintf("%q is not a purpose of an ingress gateway group", p))
}

// CheckNetwork is the invalid input of a network that is not one of the Network values.
func CheckNetwork(op errcode.Operation, n Network) error {
	switch n {
	case NetworkExternal, NetworkInternal:
		return nil
	}
	return invalid(op, fmt.Sprintf("%q is not a network of an ingress gateway group", n))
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

// CheckPortPool is the invalid input of a pool that needs more than MaxListeners listeners, a
// port outside 1 to 65535, a port named twice, and 443 as a TCP port.
func CheckPortPool(op errcode.Operation, pool PortPool) error {
	n := len(pool.HTTPS) + len(pool.TCP)
	if !slices.Contains(pool.HTTPS, httpsDefaultPort) {
		n++
	}
	if n > MaxListeners {
		return invalid(op, fmt.Sprintf("%d listeners with the one of port 443, over the limit %d", n, MaxListeners))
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
	if slices.Contains(pool.TCP, httpsDefaultPort) {
		return invalid(op, "port 443 is the default port of HTTP apps and cannot be a TCP port")
	}
	return nil
}

// CheckAllowedClientIPs is the invalid input of a zero network, one with bits set after its
// prefix (a `cidr` column refuses them) and one named twice.
func CheckAllowedClientIPs(op errcode.Operation, prefixes []netip.Prefix) error {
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

// RemovedPorts is the ports cur names and next does not name for the same protocol. Port 443 is
// not one of them: HTTP apps take it whether the pool names it or not.
func RemovedPorts(cur, next PortPool) []int {
	var out []int
	for _, port := range cur.HTTPS {
		if port != httpsDefaultPort && !slices.Contains(next.HTTPS, port) {
			out = append(out, port)
		}
	}
	for _, port := range cur.TCP {
		if !slices.Contains(next.TCP, port) {
			out = append(out, port)
		}
	}
	return out
}

// SameClientNetworks reports whether a and b, neither of which repeats a network, hold the same
// ones.
func SameClientNetworks(a, b []netip.Prefix) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(p netip.Prefix) bool { return !slices.Contains(b, p) })
}

// PortInUse is the conflict of an update that takes from the pool a port a frontend holds.
func PortInUse() error {
	return conflict(errcode.Update, "a frontend uses a port the update removes from the pool")
}

// ClientIPsRequired is the conflict of an update that empties the allowed client IPs while a
// frontend uses a TCP port: the list is what restricts the access to a TCP app.
func ClientIPsRequired() error {
	return conflict(errcode.Update, "a frontend uses a TCP port, so the allowed client IPs cannot be empty")
}

// DefaultNotUnset is the conflict of an update that takes the default mark from the default.
func DefaultNotUnset() error {
	return conflict(errcode.Update, "the default ingress gateway group of a purpose stays one until another is made the default")
}

// DefaultNotPurged is the conflict of a purge of a default group.
func DefaultNotPurged() error {
	return conflict(errcode.Purge, "a default ingress gateway group cannot be deleted")
}

// FrontendsLeft is the conflict of a purge of a group a frontend holds an address of.
func FrontendsLeft() error {
	return conflict(errcode.Purge, "a frontend still has an address of the ingress gateway group")
}

// IngressGatewaysLeft is the conflict of a purge of a group an ingress gateway serves.
func IngressGatewaysLeft() error {
	return conflict(errcode.Purge, "an ingress gateway of the ingress gateway group remains")
}

// PresetsLeft is the conflict of a purge of a group a deployment revision preset lists.
func PresetsLeft() error {
	return conflict(errcode.Purge, "a deployment revision preset lists the ingress gateway group")
}

func conflict(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg(msg)
}
