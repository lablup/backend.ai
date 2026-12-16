package notificationchannel

import (
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	Type      *query.StringFilter
	Enabled   *bool
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter

	// Rules and Labels are the conditions on the rules and the labels of the channel.
	Rules  *RuleRelationFilter
	Labels *query.EntityLabelRelationFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// RuleFilter is the condition on the rules of a channel. At least one condition is set.
type RuleFilter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	RuleType  *query.StringFilter
	ChannelID *query.UUIDFilter
	Enabled   *bool
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter
}

// IsEmpty reports whether the filter sets no condition.
func (f RuleFilter) IsEmpty() bool {
	return f.EntityID == nil && (f.Name == nil || f.Name.IsEmpty()) && (f.RuleType == nil || f.RuleType.IsEmpty()) &&
		f.ChannelID == nil && f.Enabled == nil && f.CreatedAt == nil && f.UpdatedAt == nil
}

// RuleRelationFilter is the condition of the search of a channel on its rules. Some, Every and
// None take a filter that holds at least one condition. Every holds for a channel with no
// rule. Exists true matches a channel with a rule and false one with none.
type RuleRelationFilter struct {
	Some   *RuleFilter
	Every  *RuleFilter
	None   *RuleFilter
	Exists *bool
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
	// Order is the list of order keys, the first key first. Nil is created_at descending.
	Order []query.Order[OrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }
