package ingressgatewaygroup

import (
	"fmt"
	"net/netip"

	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// MaxBulkItems is the number of items a bulk get takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create.
type CreateInput struct {
	Name             string
	Purpose          Purpose
	Network          Network
	WildcardDomain   *string
	Ports            PortPool
	AllowedClientIPs []netip.Prefix
	// IsDefault makes the group the default of its purpose in place of the one that is.
	IsDefault bool
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := CheckName(errcode.Create, in.Name); err != nil {
		return err
	}
	if err := CheckPurpose(errcode.Create, in.Purpose); err != nil {
		return err
	}
	if err := CheckNetwork(errcode.Create, in.Network); err != nil {
		return err
	}
	if in.WildcardDomain != nil {
		if err := CheckWildcardDomain(errcode.Create, *in.WildcardDomain); err != nil {
			return err
		}
	}
	if err := CheckPortPool(errcode.Create, in.Ports); err != nil {
		return err
	}
	return CheckAllowedClientIPs(errcode.Create, in.AllowedClientIPs)
}

// UpdateInput is the input of an update. A nil field stays, an empty list clears the list and a
// null wildcard domain clears the domain. The purpose is not changed.
type UpdateInput struct {
	Name             *string
	Network          *Network
	WildcardDomain   patch.Value[string]
	HTTPSPorts       *[]int
	TCPPorts         *[]int
	AllowedClientIPs *[]netip.Prefix
	// IsDefault true makes the group the default of its purpose in place of the one that is.
	// False is refused for the default.
	IsDefault *bool
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.Network == nil && in.WildcardDomain.IsOmitted() && in.HTTPSPorts == nil &&
		in.TCPPorts == nil && in.AllowedClientIPs == nil && in.IsDefault == nil
}

// Validate checks the values given. CheckPortPool checks the ports with those of the group.
func (in UpdateInput) Validate() error {
	if in.Name != nil {
		if err := CheckName(errcode.Update, *in.Name); err != nil {
			return err
		}
	}
	if in.Network != nil {
		if err := CheckNetwork(errcode.Update, *in.Network); err != nil {
			return err
		}
	}
	if domain, ok := in.WildcardDomain.Get(); ok {
		if err := CheckWildcardDomain(errcode.Update, domain); err != nil {
			return err
		}
	}
	if in.AllowedClientIPs != nil {
		return CheckAllowedClientIPs(errcode.Update, *in.AllowedClientIPs)
	}
	return nil
}

// Apply is the group as the input leaves cur.
func (in UpdateInput) Apply(cur IngressGatewayGroup) IngressGatewayGroup {
	next := cur
	if in.Name != nil {
		next.Name = *in.Name
	}
	if in.Network != nil {
		next.Network = *in.Network
	}
	if domain, ok := in.WildcardDomain.Get(); ok {
		next.WildcardDomain = &domain
	} else if in.WildcardDomain.IsNull() {
		next.WildcardDomain = nil
	}
	if in.HTTPSPorts != nil {
		next.Ports.HTTPS = *in.HTTPSPorts
	}
	if in.TCPPorts != nil {
		next.Ports.TCP = *in.TCPPorts
	}
	if in.AllowedClientIPs != nil {
		next.AllowedClientIPs = *in.AllowedClientIPs
	}
	if in.IsDefault != nil {
		next.IsDefault = *in.IsDefault
	}
	return next
}

// UpdateItem is one ingress gateway group of an update and its input.
type UpdateItem struct {
	ID    ingressgatewaygroup.IngressGatewayGroupID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() ingressgatewaygroup.IngressGatewayGroupID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// ValidateBulkIDs checks the ids of a bulk get: at least one, at most MaxBulkItems, and each
// ingress gateway group once.
func ValidateBulkIDs(op errcode.Operation, ids []ingressgatewaygroup.IngressGatewayGroupID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no ingress gateway group is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d ingress gateway groups are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[ingressgatewaygroup.IngressGatewayGroupID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("ingress gateway group %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}
