package notificationrule

import (
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	RuleType  *query.StringFilter
	ChannelID *query.UUIDFilter
	Enabled   *bool
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	// Labels and Channel are the conditions on the labels and the channel of the rule.
	Labels  *query.EntityLabelRelationFilter
	Channel *query.Relation[ChannelFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// ChannelFilter is the condition on the channel of a rule. The conditions that are set apply
// together.
type ChannelFilter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Type      *query.StringFilter
	Enabled   *bool
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderName OrderField = iota
	OrderCreatedAt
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

// DeliveryStatus is the result of a delivery.
type DeliveryStatus string

// The statuses of a delivery.
const (
	DeliveryPending   DeliveryStatus = "pending"
	DeliverySucceeded DeliveryStatus = "succeeded"
	DeliveryFailed    DeliveryStatus = "failed"
)

// Delivery is the record of one message of a rule for one change.
type Delivery struct {
	RuleID     entity.NotificationRuleID
	HistoryID  uuid.UUID
	TargetType string
	TargetID   uuid.UUID
	Status     DeliveryStatus
	Attempts   int
	// ErrorMessage is the last failure, nil when there is none.
	ErrorMessage *string
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// DeliveryInput is the input of the search of the deliveries of one rule, the newest first.
type DeliveryInput struct {
	Page query.Page
	Skip query.Skip
}

// OffsetPage returns Page.
func (in DeliveryInput) OffsetPage() query.Page { return in.Page }
