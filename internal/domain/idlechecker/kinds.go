package idlechecker

import (
	"fmt"
	"slices"

	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// Kind is the entity kind of the entity extensions of an idle checker: each checker type is
// one entity extension.
const Kind entityext.Kind = "idle_checker"

// The checker types, the names of the entity extensions.
const (
	TypeSessionLifetime = "session_lifetime"
	TypeNetworkTimeout  = "network_timeout"
	TypeUtilization     = "utilization"
)

// Spec is the spec type of the entity extensions of an idle checker. The checkers run outside
// this package, so a kind has no data to declare.
type Spec struct{}

// SessionLifetimeSettings are the settings of a session_lifetime checker.
type SessionLifetimeSettings struct {
	MaxLifetimeSeconds int `json:"max_lifetime_seconds" description:"Seconds a session may stay running. At least 1."`
}

// NetworkTimeoutSettings are the settings of a network_timeout checker.
type NetworkTimeoutSettings struct {
	MaxNetworkInactivitySeconds int `json:"max_network_inactivity_seconds" description:"Seconds a session may have neither recent network access nor an active connection. At least 1."`
}

// MetricLabel is a label key and value of a metric filter.
type MetricLabel struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// UtilizationSettings are the settings of a utilization checker.
type UtilizationSettings struct {
	MaxUnderutilizedDurationSeconds int           `json:"max_underutilized_duration_seconds" description:"Seconds the condition may stay satisfied. At least 1."`
	Threshold                       string        `json:"threshold" description:"Underutilization threshold, a decimal number in text."`
	FilterLabels                    []MetricLabel `json:"filter_labels,omitempty" description:"Label filters of the metric preset. A key is at most once."`
	GroupLabels                     []string      `json:"group_labels,omitempty" description:"Labels the query groups by."`
}

// containerMetricLabel is the filter label whose value is a container metric name.
const containerMetricLabel = "container_metric_name"

// isMetricName reports whether s is a metric name: letters, digits, '_', ':' and '-'.
func isMetricName(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == ':', r == '-':
		default:
			return false
		}
	}
	return true
}

// NewRegistry returns the registry of the checker types with the three built-in ones
// registered.
func NewRegistry() (*entityext.Registry[Spec], error) {
	r := entityext.NewRegistry[Spec](Kind)
	lifetime, err := entityext.NewShape(func(v SessionLifetimeSettings) entityext.FieldErrors {
		return atLeastOne("max_lifetime_seconds", v.MaxLifetimeSeconds)
	})
	if err != nil {
		return nil, err
	}
	network, err := entityext.NewShape(func(v NetworkTimeoutSettings) entityext.FieldErrors {
		return atLeastOne("max_network_inactivity_seconds", v.MaxNetworkInactivitySeconds)
	})
	if err != nil {
		return nil, err
	}
	utilization, err := entityext.NewShape(utilizationRules)
	if err != nil {
		return nil, err
	}
	for _, e := range []entityext.Extension[Spec]{
		{Name: TypeSessionLifetime, Settings: lifetime},
		{Name: TypeNetworkTimeout, Settings: network},
		{Name: TypeUtilization, Settings: utilization},
	} {
		if err := r.Register(e); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func atLeastOne(path string, v int) entityext.FieldErrors {
	if v < 1 {
		return entityext.FieldErrors{{Path: path, Rule: "min", Msg: "must be at least 1"}}
	}
	return nil
}

func utilizationRules(v UtilizationSettings) entityext.FieldErrors {
	errs := atLeastOne("max_underutilized_duration_seconds", v.MaxUnderutilizedDurationSeconds)
	if !query.Decimal(v.Threshold).Valid() {
		errs = append(errs, entityext.FieldError{Path: "threshold", Rule: "invalid", Msg: "must be a decimal number"})
	}
	keys := map[string]struct{}{}
	for i, l := range v.FilterLabels {
		path := fmt.Sprintf("filter_labels[%d]", i)
		if l.Key == "" {
			errs = append(errs, entityext.FieldError{Path: path + ".key", Rule: "required", Msg: "must not be empty"})
		}
		if _, dup := keys[l.Key]; dup {
			errs = append(errs, entityext.FieldError{Path: path + ".key", Rule: "unique", Msg: "a key is at most once"})
		}
		keys[l.Key] = struct{}{}
		if l.Key == containerMetricLabel && !isMetricName(l.Value) {
			errs = append(errs, entityext.FieldError{Path: path + ".value", Rule: "invalid", Msg: "a container metric name has letters, digits, '_', ':' and '-'"})
		}
	}
	return errs
}

// CheckUtilizationLabels returns invalid input for a utilization settings that names a filter
// or group label the preset does not declare. A preset that declares none for a kind of label
// accepts any.
func CheckUtilizationLabels(op errcode.Operation, s entityext.Settings, presetFilter, presetGroup []string) error {
	v, err := entityext.DecodeSettings[UtilizationSettings](s)
	if err != nil {
		return err
	}
	if len(presetFilter) > 0 {
		for _, l := range v.FilterLabels {
			if !slices.Contains(presetFilter, l.Key) {
				return invalid(op, fmt.Sprintf("filter label %q is not declared by the metric preset; allowed: %v", l.Key, presetFilter))
			}
		}
	}
	if len(presetGroup) > 0 {
		for _, l := range v.GroupLabels {
			if !slices.Contains(presetGroup, l) {
				return invalid(op, fmt.Sprintf("group label %q is not declared by the metric preset; allowed: %v", l, presetGroup))
			}
		}
	}
	return nil
}
