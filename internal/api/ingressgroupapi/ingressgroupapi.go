// Package ingressgroupapi holds the operations of the ingress group the REST handler and the
// GraphQL resolver call, and the input conversion they share.
package ingressgroupapi

import (
	"fmt"
	"net/netip"

	"github.com/lablup/backend.ai/internal/domain/capability"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgroup"
)

// Ops are the operations of the ingress group the API calls. The store methods document the
// permission and the failures of each.
type Ops interface {
	capability.Creator[ingressgroup.CreateInput, ingressgroup.IngressGroup]
	capability.Getter[ingressgroupid.IngressGroupID, ingressgroup.IngressGroup]
}

// ClientNetworks parses the allowed client IPs of a create: an address is the network of that
// address. Whether a network is a valid one is the rule of the domain input.
func ClientNetworks(ss []string) ([]netip.Prefix, error) {
	out := make([]netip.Prefix, len(ss))
	for i, s := range ss {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil || a.Zone() != "" {
				return nil, errcode.NewEntity(ingressgroup.Type(), errcode.Create, errcode.InvalidInput).
					WithMsg(fmt.Sprintf("%q is not an address or a network", s))
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out[i] = p
	}
	return out, nil
}
