package metricpreset

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The limits of the columns of `metric_presets`, and of a partial bulk operation.
const (
	MaxNameLength       = 256
	MaxMetricNameLength = 256
	MaxTimeWindowLength = 32
	MaxBulkItems        = 100
)

// TargetType tells what the metric of a preset is about.
type TargetType string

// The target types.
const (
	// TargetSession is a session metric (a container, a model service).
	TargetSession TargetType = "session"
	// TargetAgent is a node metric.
	TargetAgent TargetType = "agent"
)

// Valid reports whether t is a target type.
func (t TargetType) Valid() bool { return t == TargetSession || t == TargetAgent }

// MetricPreset is a metric preset as the layers exchange it.
type MetricPreset struct {
	ID            entity.MetricPresetID
	Name          string
	Description   *string
	Rank          int32
	CategoryID    *entity.MetricPresetCategoryID
	TargetType    *TargetType
	MetricName    string
	QueryTemplate string
	TimeWindow    *string
	FilterLabels  []string
	GroupLabels   []string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Type is the entity type of a metric preset.
func Type() entity.Type { return entity.MetricPresetKind{}.Type() }

// CreateInput is the input of a create. A nil Rank is 0.
type CreateInput struct {
	Name          string
	Description   *string
	Rank          *int
	CategoryID    *entity.MetricPresetCategoryID
	TargetType    *TargetType
	MetricName    string
	QueryTemplate string
	TimeWindow    *string
	FilterLabels  []string
	GroupLabels   []string
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	if err := checkName(errcode.Create, in.Name); err != nil {
		return err
	}
	if err := checkMetricName(errcode.Create, in.MetricName); err != nil {
		return err
	}
	if err := CheckTemplate(errcode.Create, in.QueryTemplate); err != nil {
		return err
	}
	if in.Rank != nil {
		if err := checkRank(errcode.Create, *in.Rank); err != nil {
			return err
		}
	}
	if in.TargetType != nil {
		if err := checkTargetType(errcode.Create, *in.TargetType); err != nil {
			return err
		}
	}
	if err := CheckLabels(errcode.Create, in.TargetType, in.FilterLabels, in.GroupLabels); err != nil {
		return err
	}
	if in.TimeWindow != nil {
		return checkTimeWindow(errcode.Create, *in.TimeWindow)
	}
	return nil
}

// UpdateInput is the input of an update. A field left out stays. A description, a category and
// a time window sent as null are cleared; the others are not cleared.
type UpdateInput struct {
	Name          patch.Value[string]
	Description   patch.Value[string]
	Rank          patch.Value[int]
	CategoryID    patch.Value[entity.MetricPresetCategoryID]
	TargetType    patch.Value[TargetType]
	MetricName    patch.Value[string]
	QueryTemplate patch.Value[string]
	TimeWindow    patch.Value[string]
	FilterLabels  patch.Value[[]string]
	GroupLabels   patch.Value[[]string]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Description.IsOmitted() && in.Rank.IsOmitted() && in.CategoryID.IsOmitted() &&
		in.TargetType.IsOmitted() && in.MetricName.IsOmitted() && in.QueryTemplate.IsOmitted() &&
		in.TimeWindow.IsOmitted() && in.FilterLabels.IsOmitted() && in.GroupLabels.IsOmitted()
}

// Validate checks the input: the fields that cannot be cleared are not null, and a value
// that is set passes the check of a create.
func (in UpdateInput) Validate() error {
	for _, f := range []struct {
		name string
		null bool
	}{
		{"name", in.Name.IsNull()}, {"rank", in.Rank.IsNull()}, {"targetType", in.TargetType.IsNull()},
		{"metricName", in.MetricName.IsNull()}, {"queryTemplate", in.QueryTemplate.IsNull()},
		{"filterLabels", in.FilterLabels.IsNull()}, {"groupLabels", in.GroupLabels.IsNull()},
	} {
		if f.null {
			return invalid(errcode.Update, f.name+" cannot be null")
		}
	}
	if v, ok := in.Name.Get(); ok {
		if err := checkName(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.MetricName.Get(); ok {
		if err := checkMetricName(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.QueryTemplate.Get(); ok {
		if err := CheckTemplate(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.Rank.Get(); ok {
		if err := checkRank(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.TargetType.Get(); ok {
		if err := checkTargetType(errcode.Update, v); err != nil {
			return err
		}
	}
	if v, ok := in.TimeWindow.Get(); ok {
		return checkTimeWindow(errcode.Update, v)
	}
	return nil
}

// UpdateItem is one metric preset of a partial bulk update.
type UpdateItem struct {
	ID    entity.MetricPresetID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.MetricPresetID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// checkName: 1 to MaxNameLength characters, and not only white space.
func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	if strings.TrimSpace(name) == "" {
		return invalid(op, "name is only white space")
	}
	return nil
}

func checkMetricName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxMetricNameLength {
		return invalid(op, fmt.Sprintf("metric name has %d characters, not 1 to %d", n, MaxMetricNameLength))
	}
	return nil
}

func checkRank(op errcode.Operation, rank int) error {
	if rank < 0 || rank > math.MaxInt32 {
		return invalid(op, fmt.Sprintf("rank %d is outside 0 to %d", rank, math.MaxInt32))
	}
	return nil
}

func checkTargetType(op errcode.Operation, t TargetType) error {
	if !t.Valid() {
		return invalid(op, fmt.Sprintf("%q is not a target type", string(t)))
	}
	return nil
}

// CheckLabels refuses the labels `backendai_session_id`, `backendai_kernel_id`,
// `backendai_user_id`, `backendai_project_id` and `backendai_deployment_id` in the filter and
// group labels of an agent preset. An update checks the labels the preset ends up with.
func CheckLabels(op errcode.Operation, target *TargetType, filter, group []string) error {
	if target == nil || *target != TargetAgent {
		return nil
	}
	for _, labels := range [][]string{filter, group} {
		for _, l := range labels {
			switch l {
			case "backendai_session_id", "backendai_kernel_id", "backendai_user_id", "backendai_project_id", "backendai_deployment_id":
				return invalid(op, fmt.Sprintf("an agent preset does not take the label %q", l))
			}
		}
	}
	return nil
}

// checkTimeWindow: a Prometheus duration such as `5m` or `1h30m`.
func checkTimeWindow(op errcode.Operation, w string) error {
	if utf8.RuneCountInString(w) > MaxTimeWindowLength {
		return invalid(op, fmt.Sprintf("time window is over %d characters", MaxTimeWindowLength))
	}
	if !regexp.MustCompile(windowPattern).MatchString(w) {
		return invalid(op, fmt.Sprintf("%q is not a Prometheus duration such as 5m", w))
	}
	return nil
}

// The patterns of a Prometheus duration and of a `${{ }}` placeholder.
const (
	windowPattern      = `^([0-9]+(ms|s|m|h|d|w|y))+$`
	placeholderPattern = `\$\{\{([^{}]*)\}\}`
)

// The names a template may put in `${{ }}`.
const (
	placeholderLabels  = "labels"
	placeholderWindow  = "window"
	placeholderGroupBy = "group_by"
)

// CheckTemplate checks a PromQL template: the only placeholders are `${{labels}}`,
// `${{window}}` and `${{group_by}}`, with white space allowed inside. Any other name, a
// sentence or a comment in the braces, and the old forms `{labels}`, `{window}`, `{group_by}`
// and `{{{` are refused, as are the blocks `{% %}` and `{# #}`.
func CheckTemplate(op errcode.Operation, template string) error {
	if strings.TrimSpace(template) == "" {
		return invalid(op, "query template is empty")
	}
	placeholders := regexp.MustCompile(placeholderPattern)
	for _, m := range placeholders.FindAllStringSubmatch(template, -1) {
		switch strings.TrimSpace(m[1]) {
		case placeholderLabels, placeholderWindow, placeholderGroupBy:
		default:
			return invalid(op, fmt.Sprintf("%q is not a placeholder: use ${{labels}}, ${{window}} or ${{group_by}}", m[0]))
		}
	}
	rest := placeholders.ReplaceAllString(template, "")
	for _, block := range []string{"{%", "{#"} {
		if strings.Contains(template, block) {
			return invalid(op, fmt.Sprintf("%q is a template block, which a query template does not take", block))
		}
	}
	if strings.Contains(rest, "${{") {
		return invalid(op, "a placeholder is not closed: use ${{labels}}, ${{window}} or ${{group_by}}")
	}
	for _, old := range []string{"{{{", "{labels}", "{window}", "{group_by}"} {
		if strings.Contains(rest, old) {
			return invalid(op, fmt.Sprintf("%q is the old placeholder form: use ${{labels}}, ${{window}} or ${{group_by}}", old))
		}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each metric preset once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.MetricPresetID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no metric preset is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d metric presets are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.MetricPresetID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("metric preset %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Filter is the filter of the search. The conditions that are set apply together, and And,
// Or and Not nest filters.
type Filter struct {
	EntityID   *query.UUIDFilter
	Name       *query.StringFilter
	MetricName *query.StringFilter
	CategoryID *query.UUIDFilter
	CreatedAt  *query.TimeFilter
	UpdatedAt  *query.TimeFilter

	// Labels and Category are the conditions on the labels and the category of the metric
	// preset.
	Labels   *query.EntityLabelRelationFilter
	Category *query.Relation[CategoryFilter]

	And []Filter
	Or  []Filter
	Not []Filter
}

// CategoryFilter is the condition on the category of a metric preset. The conditions that are
// set apply together.
type CategoryFilter struct {
	EntityID  *query.UUIDFilter
	Name      *query.StringFilter
	CreatedAt *query.TimeFilter
	UpdatedAt *query.TimeFilter
}

// OrderField is a field the search sorts by.
type OrderField int

// The order fields.
const (
	OrderCreatedAt OrderField = iota
	OrderUpdatedAt
	OrderName
	OrderRank
)

// SearchInput is the input of the global and the public search.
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
