package clientipmasking

import (
	"fmt"
	"net/netip"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// The prefix widths, the stored value that is NULL and the widths the NULL stands for.
const (
	MaxIPv4Prefix     = 32
	MaxIPv6Prefix     = 128
	DefaultIPv4Prefix = 24
	DefaultIPv6Prefix = 48
)

// Target is the kind of record a policy applies to.
type Target string

// The targets.
const (
	TargetDefault      Target = "default"
	TargetLoginHistory Target = "login_history"
	TargetAuditLogs    Target = "audit_logs"
)

// Mode is how a policy masks an address.
type Mode string

// The modes.
const (
	ModeNone     Mode = "none"
	ModeTruncate Mode = "truncate"
	ModeDrop     Mode = "drop"
)

// Policy is a client IP masking policy as the layers exchange it. A nil prefix is the
// default width.
type Policy struct {
	ID         entity.ClientIPMaskingPolicyID
	TargetType Target
	Mode       Mode
	IPv4Prefix *int
	IPv6Prefix *int
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// Type is the entity type of a client IP masking policy.
func Type() entity.Type { return entity.ClientIPMaskingPolicyKind{}.Type() }

// Valid reports whether t is a target.
func (t Target) Valid() bool {
	return t == TargetDefault || t == TargetLoginHistory || t == TargetAuditLogs
}

// Valid reports whether m is a mode.
func (m Mode) Valid() bool { return m == ModeNone || m == ModeTruncate || m == ModeDrop }

// Resolve returns the policy that applies to target: the policy of the target when there is
// one, else the default policy, else nil, which stores the address as it is. The policy of
// the target is used as a whole; its prefix is not taken from the default.
func Resolve(policies []Policy, target Target) *Policy {
	var fallback *Policy
	for i := range policies {
		if policies[i].TargetType == target {
			return &policies[i]
		}
		if policies[i].TargetType == TargetDefault {
			fallback = &policies[i]
		}
	}
	return fallback
}

// Mask returns the address to store for addr under policy p, and false when nothing is stored.
// A nil policy stores the address as it is. An address that is not valid is never stored.
func Mask(p *Policy, addr netip.Addr) (netip.Addr, bool) {
	if !addr.IsValid() {
		return netip.Addr{}, false
	}
	if p == nil {
		return addr, true
	}
	switch p.Mode {
	case ModeNone:
		return addr, true
	case ModeDrop:
		return netip.Addr{}, false
	case ModeTruncate:
		bits := DefaultIPv6Prefix
		if p.IPv6Prefix != nil {
			bits = *p.IPv6Prefix
		}
		if addr.Is4() || addr.Is4In6() {
			addr = addr.Unmap()
			bits = DefaultIPv4Prefix
			if p.IPv4Prefix != nil {
				bits = *p.IPv4Prefix
			}
		}
		masked, err := addr.Prefix(bits)
		if err != nil {
			return netip.Addr{}, false
		}
		return masked.Addr(), true
	}
	return netip.Addr{}, false
}

// MaskWrite returns the address text to store for addr under the policy that applies to
// target among policies, and nil when nothing is stored.
func MaskWrite(policies []Policy, target Target, addr netip.Addr) *string {
	masked, ok := Mask(Resolve(policies, target), addr)
	if !ok {
		return nil
	}
	v := masked.String()
	return &v
}

// CreateInput is the input of a create.
type CreateInput struct {
	TargetType Target
	Mode       Mode
	IPv4Prefix *int
	IPv6Prefix *int
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if !in.TargetType.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("%q is not a target type", string(in.TargetType)))
	}
	if !in.Mode.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("%q is not a mode", string(in.Mode)))
	}
	return checkPrefixes(errcode.Create, in.IPv4Prefix, in.IPv6Prefix)
}

// UpdateInput is the input of an update. A field left out stays; a prefix set to null is the
// default width. The target type cannot change.
type UpdateInput struct {
	Mode       patch.Value[Mode]
	IPv4Prefix patch.Value[int]
	IPv6Prefix patch.Value[int]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Mode.IsOmitted() && in.IPv4Prefix.IsOmitted() && in.IPv6Prefix.IsOmitted()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.Mode.IsNull() {
		return invalid(errcode.Update, "mode cannot be null")
	}
	if m, ok := in.Mode.Get(); ok && !m.Valid() {
		return invalid(errcode.Update, fmt.Sprintf("%q is not a mode", string(m)))
	}
	var v4, v6 *int
	if n, ok := in.IPv4Prefix.Get(); ok {
		v4 = &n
	}
	if n, ok := in.IPv6Prefix.Get(); ok {
		v6 = &n
	}
	return checkPrefixes(errcode.Update, v4, v6)
}

// UpdateItem is one policy of an update, the item the standard update takes.
type UpdateItem struct {
	ID    entity.ClientIPMaskingPolicyID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ClientIPMaskingPolicyID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func checkPrefixes(op errcode.Operation, v4, v6 *int) error {
	if v4 != nil && (*v4 < 0 || *v4 > MaxIPv4Prefix) {
		return invalid(op, fmt.Sprintf("ipv4 prefix %d is not 0 to %d", *v4, MaxIPv4Prefix))
	}
	if v6 != nil && (*v6 < 0 || *v6 > MaxIPv6Prefix) {
		return invalid(op, fmt.Sprintf("ipv6 prefix %d is not 0 to %d", *v6, MaxIPv6Prefix))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each policy once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ClientIPMaskingPolicyID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no client IP masking policy is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d client IP masking policies are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ClientIPMaskingPolicyID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("client IP masking policy %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID   *query.UUIDFilter
	TargetType *query.EnumFilter[Target]
	Mode       *query.EnumFilter[Mode]
	CreatedAt  *query.TimeFilter
	UpdatedAt  *query.TimeFilter

	// Labels is the condition on the labels of the policy.
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
)

// SearchInput is the input of the global search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
