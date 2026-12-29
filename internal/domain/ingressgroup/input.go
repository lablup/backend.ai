package ingressgroup

import (
	"fmt"
	"net/netip"

	"github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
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

// ValidateBulkIDs checks the ids of a bulk get: at least one, at most MaxBulkItems, and each
// ingress group once.
func ValidateBulkIDs(op errcode.Operation, ids []ingressgroup.IngressGroupID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no ingress group is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d ingress groups are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[ingressgroup.IngressGroupID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("ingress group %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}
