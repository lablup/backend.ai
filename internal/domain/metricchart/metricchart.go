package metricchart

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// Limits of a chart and of a request.
const (
	MaxNameLength  = 256
	MaxQueryLength = 8192
	MaxUnitLength  = 32
	MaxBulkItems   = 100
	MaxScopes      = 100
)

// DefaultRank is the rank of a chart created without one.
const DefaultRank = 0

// Kind is the field kind of a row of metric_charts. The owner of a row is the user who made it.
type Kind struct{}

// FieldType returns "metric_chart".
func (Kind) FieldType() entity.Type { return "metric_chart" }

// ID identifies a row of metric_charts.
type ID = entity.FieldID[Kind]

// Type is the field type of a metric chart.
func Type() entity.Type { return Kind{}.FieldType() }

// TargetType is the kind of the targets a chart is drawn for: a scope of the metric query.
type TargetType string

// The kinds of targets.
const (
	TargetSession       TargetType = "session"
	TargetDeployment    TargetType = "deployment"
	TargetUser          TargetType = "user"
	TargetProject       TargetType = "project"
	TargetDomain        TargetType = "domain"
	TargetAgent         TargetType = "agent"
	TargetResourceGroup TargetType = "resource_group"
)

// TargetTypes are every TargetType.
func TargetTypes() []TargetType {
	return []TargetType{TargetSession, TargetDeployment, TargetUser, TargetProject, TargetDomain, TargetAgent, TargetResourceGroup}
}

// Source is the metrics the query of a chart reads.
type Source string

// The sources. Only an agent and a resource group have node metrics.
const (
	SourceSessionMetric Source = "session_metric"
	SourceAgentMetric   Source = "agent_metric"
)

// Sources are every Source.
func Sources() []Source { return []Source{SourceSessionMetric, SourceAgentMetric} }

// QueryChecker checks the syntax of a PromQL query.
type QueryChecker interface {
	CheckQuery(query string) error
}

// Chart is a metric chart as the layers exchange it. A nil TargetID is every target of the kind.
type Chart struct {
	ID         ID
	UserID     entity.UserID
	TargetType TargetType
	TargetID   *uuid.UUID
	Source     Source
	Name       string
	Query      string
	Unit       *string
	Rank       int32
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// CreateInput is the input of a create. A nil Rank takes its default (WithDefaults).
type CreateInput struct {
	UserID     entity.UserID
	TargetType TargetType
	TargetID   *uuid.UUID
	Source     Source
	Name       string
	Query      string
	Unit       *string
	Rank       *int
}

// WithDefaults returns in with the values left nil set to their defaults.
func (in CreateInput) WithDefaults() CreateInput {
	if in.Rank == nil {
		rank := DefaultRank
		in.Rank = &rank
	}
	return in
}

// Chart checks the input and returns the chart it creates, without the columns the store sets.
func (in CreateInput) Chart(checker QueryChecker) (Chart, error) {
	rank := *in.WithDefaults().Rank
	c := Chart{UserID: in.UserID, TargetType: in.TargetType, TargetID: in.TargetID, Source: in.Source, Name: in.Name, Query: in.Query, Unit: in.Unit}
	if err := checkRank(errcode.Create, rank); err != nil {
		return Chart{}, err
	}
	c.Rank = int32(rank)
	if err := checkQuery(errcode.Create, checker, c.Query); err != nil {
		return Chart{}, err
	}
	return c, c.check(errcode.Create)
}

// UpdateInput is the input of an update. An omitted field stays; TargetID and Unit sent as null
// are cleared.
type UpdateInput struct {
	TargetType patch.Value[TargetType]
	TargetID   patch.Value[uuid.UUID]
	Source     patch.Value[Source]
	Name       patch.Value[string]
	Query      patch.Value[string]
	Unit       patch.Value[string]
	Rank       patch.Value[int]
}

// Validate checks the input on its own, before the chart it changes is read.
func (in UpdateInput) Validate(checker QueryChecker) error {
	if in.TargetType.IsOmitted() && in.TargetID.IsOmitted() && in.Source.IsOmitted() && in.Name.IsOmitted() &&
		in.Query.IsOmitted() && in.Unit.IsOmitted() && in.Rank.IsOmitted() {
		return invalid(errcode.Update, "no field to change")
	}
	for _, f := range []struct {
		name string
		null bool
	}{
		{"targetType", in.TargetType.IsNull()}, {"source", in.Source.IsNull()}, {"name", in.Name.IsNull()},
		{"query", in.Query.IsNull()}, {"rank", in.Rank.IsNull()},
	} {
		if f.null {
			return invalid(errcode.Update, f.name+" cannot be null")
		}
	}
	if v, ok := in.Rank.Get(); ok {
		if err := checkRank(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.Query.Get(); ok {
		return checkQuery(errcode.Update, checker, v)
	}
	return nil
}

// Apply returns cur with the changes of a validated input, checked as a whole: the source and the
// target kind are a pair. A target id belongs to its kind: a chart that has one does not change its
// target type without a targetId, sent as the new id or as null.
func (in UpdateInput) Apply(cur Chart) (Chart, error) {
	if v, ok := in.TargetType.Get(); ok {
		if v != cur.TargetType && cur.TargetID != nil && in.TargetID.IsOmitted() {
			return Chart{}, invalid(errcode.Update, "a chart with a target id changes its target type with a targetId, the new one or null")
		}
		cur.TargetType = v
	}
	if v, ok := in.TargetID.Get(); ok {
		cur.TargetID = &v
	} else if in.TargetID.IsNull() {
		cur.TargetID = nil
	}
	if v, ok := in.Source.Get(); ok {
		cur.Source = v
	}
	if v, ok := in.Name.Get(); ok {
		cur.Name = v
	}
	if v, ok := in.Query.Get(); ok {
		cur.Query = v
	}
	if v, ok := in.Unit.Get(); ok {
		cur.Unit = &v
	} else if in.Unit.IsNull() {
		cur.Unit = nil
	}
	if v, ok := in.Rank.Get(); ok {
		cur.Rank = int32(v)
	}
	return cur, cur.check(errcode.Update)
}

// check checks the fields of a chart other than the rank and the syntax of the query.
func (c Chart) check(op errcode.Operation) error {
	switch {
	case !slices.Contains(TargetTypes(), c.TargetType):
		return invalid(op, fmt.Sprintf("%q is not a target type", c.TargetType))
	case !slices.Contains(Sources(), c.Source):
		return invalid(op, fmt.Sprintf("%q is not a source", c.Source))
	case c.Source == SourceAgentMetric && c.TargetType != TargetAgent && c.TargetType != TargetResourceGroup:
		return invalid(op, "node metrics are read for an agent or a resource group only")
	case strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > MaxNameLength:
		return invalid(op, fmt.Sprintf("name is 1 to %d characters, not only spaces", MaxNameLength))
	case c.Unit != nil && (*c.Unit == "" || utf8.RuneCountInString(*c.Unit) > MaxUnitLength):
		return invalid(op, fmt.Sprintf("unit is 1 to %d characters", MaxUnitLength))
	}
	return nil
}

func checkRank(op errcode.Operation, rank int) error {
	if rank < 0 || rank > math.MaxInt32 {
		return invalid(op, fmt.Sprintf("rank %d is outside 0 to %d", rank, math.MaxInt32))
	}
	return nil
}

func checkQuery(op errcode.Operation, checker QueryChecker, q string) error {
	if n := utf8.RuneCountInString(q); n < 1 || n > MaxQueryLength {
		return invalid(op, fmt.Sprintf("query has %d characters, not 1 to %d", n, MaxQueryLength))
	}
	if err := checker.CheckQuery(q); err != nil {
		return invalid(op, "the query is not valid PromQL: "+err.Error())
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most MaxBulkItems,
// and each chart once.
func ValidateBulkIDs(ids []ID) error {
	switch {
	case len(ids) == 0:
		return invalid(errcode.Purge, "no chart is named")
	case len(ids) > MaxBulkItems:
		return invalid(errcode.Purge, fmt.Sprintf("%d charts are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[ID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(errcode.Purge, fmt.Sprintf("the chart %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// TooMany is the error of a create over the limit of the charts of a user.
func TooMany(limit int) error {
	return errcode.NewEntity(Type(), errcode.Create, errcode.Conflict).WithMsg(fmt.Sprintf("a user has at most %d charts", limit))
}

// UserNotReady is the conflict of a write on the charts of a user that is not ready.
func UserNotReady(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg("the user is not ready")
}

// Filter is the filter of the chart search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type Filter struct {
	FieldID    *query.UUIDFilter
	UserID     *query.UUIDFilter
	TargetType *query.EnumFilter[TargetType]
	TargetID   *query.UUIDFilter
	Source     *query.EnumFilter[Source]
	Name       *query.StringFilter
	CreatedAt  *query.TimeFilter
	UpdatedAt  *query.TimeFilter

	And []Filter
	Or  []Filter
	Not []Filter
}

// OrderField is a field the chart search sorts by.
type OrderField int

// The order fields of the chart search. The default order is the rank, ascending.
const (
	OrderRank OrderField = iota
	OrderName
	OrderCreatedAt
	OrderUpdatedAt
)

// SearchInput is the input of the chart search.
type SearchInput struct {
	Filter Filter
	Order  []query.Order[OrderField]
	Page   query.Page
	Skip   query.Skip
}

// OffsetPage returns Page.
func (in SearchInput) OffsetPage() query.Page { return in.Page }

// ScopedSearchInput is the input of the search of the charts of users.
type ScopedSearchInput struct {
	UserIDs []entity.UserID
	SearchInput
}

// Validate checks the scopes: at least one user, at most MaxScopes, each once.
func (in ScopedSearchInput) Validate() error {
	switch {
	case len(in.UserIDs) == 0:
		return invalid(errcode.Search, "no user is named")
	case len(in.UserIDs) > MaxScopes:
		return invalid(errcode.Search, fmt.Sprintf("%d users are named, over the limit %d", len(in.UserIDs), MaxScopes))
	}
	seen := make(map[entity.UserID]struct{}, len(in.UserIDs))
	for _, id := range in.UserIDs {
		if _, ok := seen[id]; ok {
			return invalid(errcode.Search, fmt.Sprintf("the user %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

func operation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	return rbac.Operation{EntityType: entity.UserKind{}.Type(), Permission: p, ActionName: action, CodeOperation: code}
}

// ownerOperation is an operation that answers the content of a chart: only the user of the chart
// and a superadmin pass it.
func ownerOperation(p rbac.Permission, action string, code errcode.Operation) rbac.Operation {
	op := operation(p, action, code)
	op.SelfOnly = true
	return op
}

// CreateOperation is the create of a chart: an update of the user. It is not limited to the user
// itself: its answer is what the request gave.
func CreateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: operation(rbac.PermissionUpdate, "create_metric_chart", errcode.Create)}
}

// GetOperation is the read of a chart: the user of the chart reads it.
func GetOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: ownerOperation(rbac.PermissionRead, "get_metric_chart", errcode.Read)}
}

// BulkGetOperation is the partial bulk get of charts by id: the user of each chart reads it.
func BulkGetOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: ownerOperation(rbac.PermissionRead, "bulk_get_metric_charts", errcode.Read)}
}

// ScopedSearchOperation is the read of the charts of a user: the user itself reads them.
func ScopedSearchOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: ownerOperation(rbac.PermissionRead, "search_metric_charts", errcode.Search)}
}

// UpdateOperation is the change of a chart: an update by its user.
func UpdateOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: ownerOperation(rbac.PermissionUpdate, "update_metric_chart", errcode.Update)}
}

// PurgeOperation is the delete of a chart: an update by its user.
func PurgeOperation() rbac.SingleOp {
	return rbac.SingleOp{Operation: ownerOperation(rbac.PermissionUpdate, "purge_metric_chart", errcode.Purge)}
}

// BulkPurgeOperation is the partial bulk delete of charts: an update by the user of each chart.
func BulkPurgeOperation() rbac.BulkOp {
	return rbac.BulkOp{Operation: ownerOperation(rbac.PermissionUpdate, "bulk_purge_metric_charts", errcode.Purge)}
}
