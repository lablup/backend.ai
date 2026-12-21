package resourcepolicy

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The limits of the columns of `resource_policies`, and of a partial bulk operation.
const (
	MaxNameLength     = 256
	MaxSlotNameLength = 64
	MaxTierValue      = 100
	MaxBulkItems      = 100
	// MaxQuantityIntDigits and MaxQuantityFracDigits are the digits of numeric(24,6).
	MaxQuantityIntDigits  = 18
	MaxQuantityFracDigits = 6
)

// DefaultForUnspecified is how a slot that is not in a list of limits is handled, as the
// database stores it.
type DefaultForUnspecified string

// The values of DefaultForUnspecified.
const (
	Limited   DefaultForUnspecified = "LIMITED"
	Unlimited DefaultForUnspecified = "UNLIMITED"
)

// Valid reports whether d is one of the two values.
func (d DefaultForUnspecified) Valid() bool { return d == Limited || d == Unlimited }

// Limit is the limit of one resource slot. A nil Quantity is no limit; otherwise it is a
// decimal in the text form of PostgreSQL numeric.
type Limit struct {
	SlotName string
	Quantity *string
}

// ResourcePolicy is a resource policy with its slot limits.
type ResourcePolicy struct {
	ID                    entity.ResourcePolicyID
	Name                  string
	DefaultForUnspecified DefaultForUnspecified
	// IsUserDefault marks the policy a user made with no policy takes. At most one policy has it.
	IsUserDefault bool
	// IsProjectDefault marks the policy a project made with no policy takes. At most one policy has it.
	IsProjectDefault bool
	// TotalResourceSlots is the limit of each slot, in the order of the slot types.
	TotalResourceSlots []Limit
	// MaxPendingSessionResourceSlots is nil when the policy has no limit on the slots of the
	// pending sessions.
	MaxPendingSessionResourceSlots []Limit
	MaxConcurrentSessions          *int
	MaxConcurrentSftpSessions      *int
	MaxContainersPerSession        *int
	MaxPendingSessionCount         *int
	MaxTier                        *int
	AllowSudo                      *bool
	ContainerUidMin                *int
	ContainerUidMax                *int
	MaxSessionCountPerModelSession *int
	MaxCustomizedImageCount        *int
	MaxConcurrentLogins            *int
	MaxNetworkCount                *int
	CreatedAt                      time.Time
	UpdatedAt                      time.Time
}

// Type is the entity type of a resource policy.
func Type() entity.Type { return entity.ResourcePolicyKind{}.Type() }

// Counts are the nullable integer limits of a resource policy. A nil field is no limit.
type Counts struct {
	MaxConcurrentSessions          *int
	MaxConcurrentSftpSessions      *int
	MaxContainersPerSession        *int
	MaxPendingSessionCount         *int
	MaxTier                        *int
	ContainerUidMin                *int
	ContainerUidMax                *int
	MaxSessionCountPerModelSession *int
	MaxCustomizedImageCount        *int
	MaxConcurrentLogins            *int
	MaxNetworkCount                *int
}

// CreateInput is the input of a create. A nil limit is no limit, a nil DefaultForUnspecified
// is Limited and a nil MaxPendingSessionResourceSlots is no limit on the pending sessions.
type CreateInput struct {
	Name                           string
	DefaultForUnspecified          *DefaultForUnspecified
	TotalResourceSlots             []Limit
	MaxPendingSessionResourceSlots []Limit
	Counts                         Counts
	AllowSudo                      *bool
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > MaxNameLength {
		return invalid(errcode.Create, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	if in.DefaultForUnspecified != nil && !in.DefaultForUnspecified.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("%q is not a value of defaultForUnspecified", string(*in.DefaultForUnspecified)))
	}
	if err := ValidateLimits(errcode.Create, "totalResourceSlots", in.TotalResourceSlots); err != nil {
		return err
	}
	if err := ValidateLimits(errcode.Create, "maxPendingSessionResourceSlots", in.MaxPendingSessionResourceSlots); err != nil {
		return err
	}
	return in.Counts.validate(errcode.Create)
}

// UpdateInput is the input of an update. A field left out stays; a nullable limit set to null
// is cleared. A list of slots replaces the list of the policy. The name does not change.
type UpdateInput struct {
	DefaultForUnspecified *DefaultForUnspecified
	// TotalResourceSlots replaces the total limits when it is not nil.
	TotalResourceSlots *[]Limit
	// MaxPendingSessionResourceSlots replaces the pending limits when set and removes them when null.
	MaxPendingSessionResourceSlots patch.Value[[]Limit]
	MaxConcurrentSessions          patch.Value[int]
	MaxConcurrentSftpSessions      patch.Value[int]
	MaxContainersPerSession        patch.Value[int]
	MaxPendingSessionCount         patch.Value[int]
	MaxTier                        patch.Value[int]
	AllowSudo                      patch.Value[bool]
	ContainerUidMin                patch.Value[int]
	ContainerUidMax                patch.Value[int]
	MaxSessionCountPerModelSession patch.Value[int]
	MaxCustomizedImageCount        patch.Value[int]
	MaxConcurrentLogins            patch.Value[int]
	MaxNetworkCount                patch.Value[int]
	// IsUserDefault true makes the policy the user default and takes the mark from the former
	// default. false and null are invalid input: the default changes by setting another policy.
	IsUserDefault patch.Value[bool]
	// IsProjectDefault is IsUserDefault for the project default.
	IsProjectDefault patch.Value[bool]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.DefaultForUnspecified == nil && in.TotalResourceSlots == nil && in.MaxPendingSessionResourceSlots.IsOmitted() &&
		in.counts().IsEmpty() && in.AllowSudo.IsOmitted() && !in.SetsDefault()
}

// SetsDefault reports whether the input sets is_user_default or is_project_default.
func (in UpdateInput) SetsDefault() bool {
	return !in.IsUserDefault.IsOmitted() || !in.IsProjectDefault.IsOmitted()
}

// counts lists the nullable integer fields of the input by their column name.
func (in UpdateInput) counts() Patches {
	return Patches{
		"max_concurrent_sessions": in.MaxConcurrentSessions, "max_concurrent_sftp_sessions": in.MaxConcurrentSftpSessions,
		"max_containers_per_session": in.MaxContainersPerSession, "max_pending_session_count": in.MaxPendingSessionCount,
		"max_tier": in.MaxTier, "container_uid_min": in.ContainerUidMin, "container_uid_max": in.ContainerUidMax,
		"max_session_count_per_model_session": in.MaxSessionCountPerModelSession,
		"max_customized_image_count":          in.MaxCustomizedImageCount, "max_concurrent_logins": in.MaxConcurrentLogins,
		"max_network_count": in.MaxNetworkCount,
	}
}

// Patches holds the integer patches of an update by column name.
type Patches map[string]patch.Value[int]

// IsEmpty reports whether no patch is set.
func (p Patches) IsEmpty() bool {
	for _, v := range p {
		if !v.IsOmitted() {
			return false
		}
	}
	return true
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if in.IsUserDefault.IsNull() || in.IsProjectDefault.IsNull() {
		return invalid(errcode.Update, "is_user_default and is_project_default cannot be null")
	}
	if v, ok := in.IsUserDefault.Get(); ok && !v {
		return invalid(errcode.Update, "is_user_default cannot be false: the default changes by setting another policy to true")
	}
	if v, ok := in.IsProjectDefault.Get(); ok && !v {
		return invalid(errcode.Update, "is_project_default cannot be false: the default changes by setting another policy to true")
	}
	if in.DefaultForUnspecified != nil && !in.DefaultForUnspecified.Valid() {
		return invalid(errcode.Update, fmt.Sprintf("%q is not a value of defaultForUnspecified", string(*in.DefaultForUnspecified)))
	}
	if in.TotalResourceSlots != nil {
		if err := ValidateLimits(errcode.Update, "totalResourceSlots", *in.TotalResourceSlots); err != nil {
			return err
		}
	}
	if list, ok := in.MaxPendingSessionResourceSlots.Get(); ok {
		if err := ValidateLimits(errcode.Update, "maxPendingSessionResourceSlots", list); err != nil {
			return err
		}
	}
	for name, v := range in.counts() {
		if n, ok := v.Get(); ok {
			if err := checkCount(errcode.Update, name, n); err != nil {
				return err
			}
		}
	}
	if n, ok := in.MaxTier.Get(); ok && n > MaxTierValue {
		return invalid(errcode.Update, fmt.Sprintf("max_tier %d is over %d", n, MaxTierValue))
	}
	lo, hasLo := in.ContainerUidMin.Get()
	hi, hasHi := in.ContainerUidMax.Get()
	if hasLo && hasHi && lo > hi {
		return invalid(errcode.Update, "container_uid_min is over container_uid_max")
	}
	return nil
}

// UpdateItem is one resource policy of a partial bulk update.
type UpdateItem struct {
	ID    entity.ResourcePolicyID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ResourcePolicyID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkCount(op errcode.Operation, name string, n int) error {
	if n < 0 || n > math.MaxInt32 {
		return invalid(op, fmt.Sprintf("%s %d is outside 0 to %d", name, n, math.MaxInt32))
	}
	return nil
}

func (c Counts) validate(op errcode.Operation) error {
	for name, v := range map[string]*int{
		"max_concurrent_sessions": c.MaxConcurrentSessions, "max_concurrent_sftp_sessions": c.MaxConcurrentSftpSessions,
		"max_containers_per_session": c.MaxContainersPerSession, "max_pending_session_count": c.MaxPendingSessionCount,
		"max_tier": c.MaxTier, "container_uid_min": c.ContainerUidMin, "container_uid_max": c.ContainerUidMax,
		"max_session_count_per_model_session": c.MaxSessionCountPerModelSession,
		"max_customized_image_count":          c.MaxCustomizedImageCount, "max_concurrent_logins": c.MaxConcurrentLogins,
		"max_network_count": c.MaxNetworkCount,
	} {
		if v == nil {
			continue
		}
		if err := checkCount(op, name, *v); err != nil {
			return err
		}
	}
	if c.MaxTier != nil && *c.MaxTier > MaxTierValue {
		return invalid(op, fmt.Sprintf("max_tier %d is over %d", *c.MaxTier, MaxTierValue))
	}
	if c.ContainerUidMin != nil && c.ContainerUidMax != nil && *c.ContainerUidMin > *c.ContainerUidMax {
		return invalid(op, "container_uid_min is over container_uid_max")
	}
	return nil
}

// ValidateLimits checks a list of limits: each slot name of 1 to 64 characters, each slot at
// most once, and each quantity a non-negative decimal.
func ValidateLimits(op errcode.Operation, field string, limits []Limit) error {
	seen := make(map[string]struct{}, len(limits))
	for _, l := range limits {
		if n := utf8.RuneCountInString(l.SlotName); n < 1 || n > MaxSlotNameLength {
			return invalid(op, fmt.Sprintf("%s: slot name has %d characters, not 1 to %d", field, n, MaxSlotNameLength))
		}
		if _, ok := seen[l.SlotName]; ok {
			return invalid(op, fmt.Sprintf("%s: slot %s is named twice", field, l.SlotName))
		}
		seen[l.SlotName] = struct{}{}
		if l.Quantity != nil && !isDecimal(*l.Quantity) {
			return invalid(op, fmt.Sprintf("%s: the quantity of slot %s is not a non-negative decimal", field, l.SlotName))
		}
		if l.Quantity != nil && !fitsQuantity(*l.Quantity) {
			return invalid(op, fmt.Sprintf("%s: the quantity of slot %s has over %d integer digits or %d decimal places", field, l.SlotName, MaxQuantityIntDigits, MaxQuantityFracDigits))
		}
	}
	return nil
}

// fitsQuantity reports whether a decimal fits numeric(24,6): at most MaxQuantityIntDigits integer
// digits and MaxQuantityFracDigits decimal places, not counting leading and trailing zeros.
func fitsQuantity(s string) bool {
	whole, frac, _ := strings.Cut(s, ".")
	return len(strings.TrimLeft(whole, "0")) <= MaxQuantityIntDigits && len(strings.TrimRight(frac, "0")) <= MaxQuantityFracDigits
}

// isDecimal reports whether s is digits with an optional fraction, such as "12" or "0.50".
func isDecimal(s string) bool {
	whole, frac, hasDot := strings.Cut(s, ".")
	digits := func(t string) bool {
		for _, r := range t {
			if r < '0' || r > '9' {
				return false
			}
		}
		return true
	}
	if whole == "" || !digits(whole) || (hasDot && (frac == "" || !digits(frac))) {
		return false
	}
	return true
}

// ValidateBulkItems checks the items of a partial bulk update: the default marks are set by an
// update of one policy, which has the superadmin gate of the mark, so an item that sets one is
// invalid input.
func ValidateBulkItems(items []UpdateItem) error {
	for _, it := range items {
		if it.Input.SetsDefault() {
			return invalid(errcode.Update, "is_user_default and is_project_default are set by an update of one resource policy, not by a partial bulk update")
		}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each resource policy once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ResourcePolicyID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no resource policy is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d resource policies are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ResourcePolicyID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("resource policy %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	CreatedAt *query.TimeFilter

	MaxConcurrentSessions          *query.IntFilter
	MaxConcurrentSftpSessions      *query.IntFilter
	MaxContainersPerSession        *query.IntFilter
	MaxPendingSessionCount         *query.IntFilter
	MaxTier                        *query.IntFilter
	ContainerUidMin                *query.IntFilter
	ContainerUidMax                *query.IntFilter
	MaxSessionCountPerModelSession *query.IntFilter
	MaxCustomizedImageCount        *query.IntFilter
	MaxConcurrentLogins            *query.IntFilter
	MaxNetworkCount                *query.IntFilter

	AllowSudo *bool
	Labels    *query.EntityLabelRelationFilter

	// Users, Projects and Domains are the conditions on the users, projects and domains that
	// use the policy.
	Users    *query.Relation[UserFilter]
	Projects *query.Relation[ProjectFilter]
	Domains  *query.Relation[DomainFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderName
)

// SearchInput is the input of the global and the scoped search.
type SearchInput struct {
	Filter Filter
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// Scope is a user, a project or a domain whose resource policy the search reads.
type Scope struct {
	ID entity.RuntimeID
}

// Runtime returns the entity id of the scope.
func (s Scope) Runtime() entity.RuntimeID { return s.ID }

// UserScope returns the scope of a user.
func UserScope(id entity.UserID) Scope { return Scope{ID: id.Runtime()} }

// ProjectScope returns the scope of a project.
func ProjectScope(id entity.ProjectID) Scope { return Scope{ID: id.Runtime()} }

// DomainScope returns the scope of a domain.
func DomainScope(id entity.DomainID) Scope { return Scope{ID: id.Runtime()} }

// AggregateInput is the input of the global aggregate: the filter of the search, and the
// answer is the count of the rows that match.
type AggregateInput struct {
	Filter Filter
}

// PurgeBlocked is the conflict of a purge of a resource policy that a user, a project, a domain or
// an assignment of one of them still names.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a user, a project, a domain or a resource group assignment still uses the resource policy")
}

// PurgeDefault is the conflict of a purge of the policy that is the user default or the project
// default: the default changes by setting another policy.
func PurgeDefault() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("the resource policy is the user default or the project default: set another policy as the default first")
}
