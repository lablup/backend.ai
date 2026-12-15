package deployment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// Limits of the inputs.
const (
	MaxNameLength = 256
	// MaxBulkItems is the number of items a partial bulk operation takes at most.
	MaxBulkItems = 100
)

// The deployment strategies.
const (
	StrategyRolling   = "rolling"
	StrategyBlueGreen = "blue_green"
	StrategyCanary    = "canary"
)

// UpdateInput is the input of an update. A field left out stays. Changing ReplicaCount
// clears the replica count auto scaling decided.
type UpdateInput struct {
	Name                 patch.Value[string]
	Tags                 patch.Value[[]string]
	OpenToPublic         patch.Value[bool]
	ReplicaCount         patch.Value[int32]
	Strategy             patch.Value[string]
	StrategySettings     patch.Value[json.RawMessage]
	RevisionHistoryLimit patch.Value[int32]
	DeployingTimeoutSecs patch.Value[int32]
	AgentSelectionPolicy patch.Value[AgentSelectionPolicy]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Tags.IsOmitted() && in.OpenToPublic.IsOmitted() &&
		in.ReplicaCount.IsOmitted() && in.Strategy.IsOmitted() && in.StrategySettings.IsOmitted() &&
		in.RevisionHistoryLimit.IsOmitted() && in.DeployingTimeoutSecs.IsOmitted() &&
		in.AgentSelectionPolicy.IsOmitted()
}

// Validate checks the input. A field of the update is not null.
func (in UpdateInput) Validate() error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
	}
	nulls := []struct {
		name string
		null bool
	}{
		{"name", in.Name.IsNull()}, {"tags", in.Tags.IsNull()}, {"openToPublic", in.OpenToPublic.IsNull()},
		{"replicaCount", in.ReplicaCount.IsNull()}, {"strategy", in.Strategy.IsNull()},
		{"strategySettings", in.StrategySettings.IsNull()}, {"revisionHistoryLimit", in.RevisionHistoryLimit.IsNull()},
		{"deployingTimeoutSeconds", in.DeployingTimeoutSecs.IsNull()}, {"agentSelectionPolicy", in.AgentSelectionPolicy.IsNull()},
	}
	for _, n := range nulls {
		if n.null {
			return invalid(n.name + " cannot be null")
		}
	}
	if in.Strategy.IsSet() && in.StrategySettings.IsOmitted() {
		return invalid("changing strategy needs strategySettings")
	}
	if name, ok := in.Name.Get(); ok {
		if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength || strings.TrimSpace(name) == "" {
			return invalid(fmt.Sprintf("name is 1 to %d characters and not only spaces", MaxNameLength))
		}
	}
	if n, ok := in.ReplicaCount.Get(); ok && n < 0 {
		return invalid("replicaCount is 0 or more")
	}
	if n, ok := in.RevisionHistoryLimit.Get(); ok && n < 1 {
		return invalid("revisionHistoryLimit is 1 or more")
	}
	if n, ok := in.DeployingTimeoutSecs.Get(); ok && n < 1 {
		return invalid("deployingTimeoutSeconds is 1 or more")
	}
	if p, ok := in.AgentSelectionPolicy.Get(); ok && p != AgentSelectionStrict && p != AgentSelectionPreferred {
		return invalid(fmt.Sprintf("%q is not an agent selection policy", string(p)))
	}
	return nil
}

// UpdateItem is one deployment of a partial bulk update.
type UpdateItem struct {
	ID    entity.DeploymentID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.DeploymentID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func updateConflict() error {
	return errcode.NewEntity(Type(), errcode.Update, errcode.Conflict).WithMsg("the termination of the deployment is requested")
}

// CheckUpdatable returns a conflict for a deployment whose termination is requested, which no
// update changes.
func CheckUpdatable(desired DesiredState) error {
	if desired == DesiredTerminated {
		return updateConflict()
	}
	return nil
}

// ChangesStrategy reports whether the input sets the strategy or its settings.
func (in UpdateInput) ChangesStrategy() bool {
	return !in.Strategy.IsOmitted() || !in.StrategySettings.IsOmitted()
}

// EffectiveStrategy returns the strategy and the settings the row has after the update: the input
// where it sets them, the current ones where it does not.
func (in UpdateInput) EffectiveStrategy(current string, settings []byte) (string, []byte) {
	if s, ok := in.Strategy.Get(); ok {
		current = s
	}
	if s, ok := in.StrategySettings.Get(); ok {
		settings = s
	}
	return current, settings
}

// CheckStrategy checks a strategy and its settings for the operation op: the strategy is one
// the server offers, the settings are an object with the keys of the strategy only, no value
// is null, a count or a number of seconds is an integer, and each value is in range. A
// missing key takes its default.
func CheckStrategy(op errcode.Operation, strategy string, settings []byte) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	obj := map[string]json.RawMessage{}
	if t := bytes.TrimSpace(settings); len(t) > 0 {
		if err := json.Unmarshal(t, &obj); err != nil || obj == nil {
			return invalid("strategySettings is a JSON object")
		}
	}
	keys, ok := strategyKeys[strategy]
	if !ok {
		return invalid(fmt.Sprintf("%q is not a deployment strategy", strategy))
	}
	for k, raw := range obj {
		if !slices.Contains(keys, k) {
			return invalid(fmt.Sprintf("%q is not a setting of the %s strategy", k, strategy))
		}
		if isNull(raw) {
			return invalid(k + " cannot be null")
		}
	}
	return checkSettingValues(strategy, obj, invalid)
}

var strategyKeys = map[string][]string{
	StrategyRolling:   {"max_surge", "max_unavailable"},
	StrategyBlueGreen: {"auto_promote", "promote_delay_seconds"},
	StrategyCanary:    {"step_weight", "step_interval_seconds"},
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

func checkSettingValues(strategy string, obj map[string]json.RawMessage, invalid func(string) error) error {
	switch strategy {
	case StrategyRolling:
		surge, err := surgeAmount(obj["max_surge"], 0.5, invalid)
		if err != nil {
			return err
		}
		unavailable, err := surgeAmount(obj["max_unavailable"], 0, invalid)
		if err != nil {
			return err
		}
		if surge == 0 && unavailable == 0 {
			return invalid("max_surge and max_unavailable cannot both be 0")
		}
	case StrategyBlueGreen:
		if raw, ok := obj["auto_promote"]; ok {
			var b bool
			if json.Unmarshal(raw, &b) != nil {
				return invalid("auto_promote is a boolean")
			}
		}
		return checkInt(obj, "promote_delay_seconds", 0, math.MaxInt32, invalid)
	case StrategyCanary:
		if err := checkInt(obj, "step_weight", 1, 100, invalid); err != nil {
			return err
		}
		return checkInt(obj, "step_interval_seconds", 0, math.MaxInt32, invalid)
	}
	return nil
}

// checkInt checks that the key, when present, is an integer in [lo, hi].
func checkInt(obj map[string]json.RawMessage, key string, lo, hi int64, invalid func(string) error) error {
	raw, ok := obj[key]
	if !ok {
		return nil
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil || n < lo || n > hi {
		return invalid(fmt.Sprintf("%s is an integer from %d to %d", key, lo, hi))
	}
	return nil
}

// surgeAmount reads `{count: n}` or `{percent: p}` of the rolling settings and returns a
// value that is 0 only when the amount is 0. A missing key is the default percent.
func surgeAmount(raw json.RawMessage, defaultPercent float64, invalid func(string) error) (float64, error) {
	if raw == nil {
		return defaultPercent, nil
	}
	const msg = "max_surge and max_unavailable take exactly one of count and percent"
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil || len(v) != 1 {
		return 0, invalid(msg)
	}
	if c, ok := v["count"]; ok {
		var n int32
		if json.Unmarshal(c, &n) != nil || n < 0 || isNull(c) {
			return 0, invalid("count is an integer of 0 or more")
		}
		return float64(n), nil
	}
	p, ok := v["percent"]
	if !ok {
		return 0, invalid(msg)
	}
	var f float64
	if json.Unmarshal(p, &f) != nil || isNull(p) || f < 0 || f > 1 {
		return 0, invalid("percent is a number from 0 to 1")
	}
	return f, nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each deployment once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.DeploymentID) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
	}
	switch {
	case len(ids) == 0:
		return invalid("no deployment is named")
	case len(ids) > MaxBulkItems:
		return invalid(fmt.Sprintf("%d deployments are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.DeploymentID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(fmt.Sprintf("deployment %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}
