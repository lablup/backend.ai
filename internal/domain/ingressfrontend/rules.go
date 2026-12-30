package ingressfrontend

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	entityfrontend "github.com/lablup/backend.ai/internal/domain/entity/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

const (
	// MaxSubdomainLength is the length limit of the name of an address, that of a DNS label.
	MaxSubdomainLength = 63
	// DefaultHTTPSPort is the port of an HTTP app that names none. Frontends share it.
	DefaultHTTPSPort = entityfrontend.DefaultHTTPSPort
	// MaxAppNameLength is the length limit of the app name of a session backend in characters,
	// the size of the `ingress_backends.app_name` column.
	MaxAppNameLength = 64

	maxPort = 65535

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

// CheckAppName is the invalid input of an app name that is not 1 to MaxAppNameLength
// characters.
func CheckAppName(owner entity.Type, op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxAppNameLength {
		return invalid(owner, op, fmt.Sprintf("app name has %d characters, not 1 to %d", n, MaxAppNameLength))
	}
	return nil
}

// CheckTargetPort is the invalid input of a port of a deployment that is not 1 to 65535.
func CheckTargetPort(owner entity.Type, op errcode.Operation, port int) error {
	if port < 1 || port > maxPort {
		return invalid(owner, op, fmt.Sprintf("target port %d is not 1 to %d", port, maxPort))
	}
	return nil
}

// CheckHTTPSPort is the invalid input of a port of an HTTP app that is neither
// DefaultHTTPSPort nor in the HTTPS ports of the pool of the group.
func CheckHTTPSPort(owner entity.Type, op errcode.Operation, port int, pool []int) error {
	if port != DefaultHTTPSPort && !slices.Contains(pool, port) {
		return invalid(owner, op, fmt.Sprintf("port %d is not an HTTPS port of the ingress gateway group", port))
	}
	return nil
}

// CheckTCPPort is the invalid input of a port of a TCP app that is not in the TCP ports of the
// pool of the group.
func CheckTCPPort(owner entity.Type, op errcode.Operation, port int, pool []int) error {
	if !slices.Contains(pool, port) {
		return invalid(owner, op, fmt.Sprintf("port %d is not a TCP port of the ingress gateway group", port))
	}
	return nil
}

// Rules is the format rules above as the value a store that imports no entity package takes.
type Rules struct{}

// CheckAppName is CheckAppName.
func (Rules) CheckAppName(owner entity.Type, op errcode.Operation, name string) error {
	return CheckAppName(owner, op, name)
}

// CheckTargetPort is CheckTargetPort.
func (Rules) CheckTargetPort(owner entity.Type, op errcode.Operation, port int) error {
	return CheckTargetPort(owner, op, port)
}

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
