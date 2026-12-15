package retentionpolicy

import (
	"fmt"
	"math"
	"time"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MinRetentionDays is the shortest period a policy keeps a record.
const MinRetentionDays = 1

// Category is the kind of record a policy keeps.
type Category string

// The categories.
const (
	CategoryLogs                Category = "logs"
	CategoryLogin               Category = "login"
	CategoryTransitionHistory   Category = "transition_history"
	CategoryRuntimeObservations Category = "runtime_observations"
	CategoryRolesInvitations    Category = "roles_invitations"
	CategoryDeployments         Category = "deployments"
	CategorySessions            Category = "sessions"
	CategoryUsageRecords        Category = "usage_records"
	CategoryUsageBuckets        Category = "usage_buckets"
	CategoryProjects            Category = "projects"
)

// Categories lists every category.
func Categories() []Category {
	return []Category{
		CategoryLogs, CategoryLogin, CategoryTransitionHistory, CategoryRuntimeObservations,
		CategoryRolesInvitations, CategoryDeployments, CategorySessions, CategoryUsageRecords,
		CategoryUsageBuckets, CategoryProjects,
	}
}

// Valid reports whether c is a category.
func (c Category) Valid() bool {
	for _, v := range Categories() {
		if c == v {
			return true
		}
	}
	return false
}

// Policy is a retention policy as the layers exchange it.
type Policy struct {
	ID                  entity.RetentionPolicyID
	Category            Category
	RetentionPeriodDays int
	Enabled             bool
	// LastSweptAt is the time the sweep last finished the category. Nil before the first sweep.
	LastSweptAt *time.Time
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Type is the entity type of a retention policy.
func Type() entity.Type { return entity.RetentionPolicyKind{}.Type() }

// CreateInput is the input of a create.
type CreateInput struct {
	Category            Category
	RetentionPeriodDays int
	// Enabled is nil for the default, true.
	Enabled *bool
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if !in.Category.Valid() {
		return invalid(errcode.Create, fmt.Sprintf("%q is not a category", string(in.Category)))
	}
	return checkDays(errcode.Create, &in.RetentionPeriodDays)
}

// UpdateInput is the input of an update. A field that is nil stays. The category cannot change.
type UpdateInput struct {
	RetentionPeriodDays *int
	Enabled             *bool
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool { return in.RetentionPeriodDays == nil && in.Enabled == nil }

// Validate checks the input.
func (in UpdateInput) Validate() error {
	return checkDays(errcode.Update, in.RetentionPeriodDays)
}

// UpdateItem is one policy of an update, the item the standard update takes.
type UpdateItem struct {
	ID    entity.RetentionPolicyID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.RetentionPolicyID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func checkDays(op errcode.Operation, days *int) error {
	if days == nil {
		return nil
	}
	if *days < MinRetentionDays || *days > math.MaxInt32 {
		return invalid(op, fmt.Sprintf("retention period %d days is outside %d to %d", *days, MinRetentionDays, math.MaxInt32))
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each policy once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.RetentionPolicyID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no retention policy is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d retention policies are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.RetentionPolicyID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("retention policy %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID    *query.UUIDFilter
	Category    *query.EnumFilter[Category]
	Enabled     *bool
	LastSweptAt *query.TimeFilter
	CreatedAt   *query.TimeFilter
	UpdatedAt   *query.TimeFilter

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
	OrderCategory OrderField = iota
	OrderCreatedAt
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
