package ingressfrontend

import (
	"fmt"
	"slices"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// MaxSubdomainLength is the length limit of the name of an address, that of a DNS label.
	MaxSubdomainLength = 63
	// DefaultHTTPSPort is the port of an HTTP app that names none. Frontends share it.
	DefaultHTTPSPort = 443

	field = "ingress_frontend"
)

func invalid(owner entity.Type, op errcode.Operation, msg string) error {
	return errcode.NewField(owner, field, op, errcode.InvalidInput).WithMsg(msg)
}

// CheckSubdomain is the invalid input of a name that is not one DNS label: 1 to
// MaxSubdomainLength lower case letters, digits and `-`, starting and ending with a letter or a
// digit. owner is the type of the session or the deployment.
func CheckSubdomain(owner entity.Type, op errcode.Operation, name string) error {
	if name == "" || len(name) > MaxSubdomainLength || name[0] == '-' || name[len(name)-1] == '-' ||
		strings.ContainsFunc(name, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-'
		}) {
		return invalid(owner, op, fmt.Sprintf("name is not 1 to %d lower case letters, digits and `-`, starting and ending with a letter or a digit", MaxSubdomainLength))
	}
	return nil
}

// CheckHTTPSPort is the invalid input of a port of an HTTP app that is neither
// DefaultHTTPSPort nor in the HTTPS ports of the pool of the group.
func CheckHTTPSPort(owner entity.Type, op errcode.Operation, port int, pool []int) error {
	if port != DefaultHTTPSPort && !slices.Contains(pool, port) {
		return invalid(owner, op, fmt.Sprintf("port %d is not an HTTPS port of the ingress group", port))
	}
	return nil
}

// CheckTCPPort is the invalid input of a port of a TCP app that is not in the TCP ports of the
// pool of the group.
func CheckTCPPort(owner entity.Type, op errcode.Operation, port int, pool []int) error {
	if !slices.Contains(pool, port) {
		return invalid(owner, op, fmt.Sprintf("port %d is not a TCP port of the ingress group", port))
	}
	return nil
}

// Rules is the format rules above as the value a store that imports no entity package takes.
type Rules struct{}

// CheckSubdomain is CheckSubdomain.
func (Rules) CheckSubdomain(owner entity.Type, op errcode.Operation, name string) error {
	return CheckSubdomain(owner, op, name)
}

// CheckHTTPSPort is CheckHTTPSPort.
func (Rules) CheckHTTPSPort(owner entity.Type, op errcode.Operation, port int, pool []int) error {
	return CheckHTTPSPort(owner, op, port, pool)
}

// CheckTCPPort is CheckTCPPort.
func (Rules) CheckTCPPort(owner entity.Type, op errcode.Operation, port int, pool []int) error {
	return CheckTCPPort(owner, op, port, pool)
}
