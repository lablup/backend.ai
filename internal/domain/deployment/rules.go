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
	Name         patch.Value[string]
	Tags         patch.Value[[]string]
	OpenToPublic patch.Value[bool]
	// RoutePort is cleared by null.
	RoutePort            patch.Value[int32]
	ReplicaCount         patch.Value[int32]
	Strategy             patch.Value[string]
	StrategySettings     patch.Value[json.RawMessage]
	RevisionHistoryLimit patch.Value[int32]
	DeployingTimeoutSecs patch.Value[int32]
	AgentSelectionPolicy patch.Value[AgentSelectionPolicy]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Tags.IsOmitted() && in.OpenToPublic.IsOmitted() && in.RoutePort.IsOmitted() &&
		in.ReplicaCount.IsOmitted() && in.Strategy.IsOmitted() && in.StrategySettings.IsOmitted() &&
		in.RevisionHistoryLimit.IsOmitted() && in.DeployingTimeoutSecs.IsOmitted() &&
		in.AgentSelectionPolicy.IsOmitted()
}

// EffectiveReplicaCount is the replica count the worker aims at: the desired count when an
// auto scaling rule set one, else the count the user set.
func (d Deployment) EffectiveReplicaCount() int32 {
	if d.DesiredReplicaCount != nil {
		return *d.DesiredReplicaCount
	}
	return d.ReplicaCount
}

// WorkerFieldsDiffer reports whether two states of a deployment differ in a field the worker
// reads: the effective replica count, the strategy and its settings, the public flag, the route port, the deploying
// timeout and the agent selection policy. A name, tags or history limit change needs no worker.
func WorkerFieldsDiffer(before, after Deployment) bool {
	return before.EffectiveReplicaCount() != after.EffectiveReplicaCount() || before.Strategy != after.Strategy ||
		!bytes.Equal(before.StrategySettings, after.StrategySettings) || before.OpenToPublic != after.OpenToPublic || !equalPort(before.RoutePort, after.RoutePort) ||
		before.DeployingTimeoutSecs != after.DeployingTimeoutSecs || before.AgentSelectionPolicy != after.AgentSelectionPolicy
}

func equalPort(a, b *int32) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Validate checks the input. A field of the update is not null, except routePort.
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
	if n, ok := in.RoutePort.Get(); ok && (n < 1 || n > maxPortNumber) {
		return invalid(fmt.Sprintf("routePort is 1 to %d", maxPortNumber))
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

// CheckPurgeable refuses the purge of a deployment that is not terminated.
func CheckPurgeable(state State) error {
	if state != StateTerminated {
		return Conflict(errcode.Purge, "the deployment is not terminated")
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
	c := settingsCheck{op: op, strategy: strategy, obj: map[string]json.RawMessage{}}
	if t := bytes.TrimSpace(settings); len(t) > 0 {
		if err := json.Unmarshal(t, &c.obj); err != nil || c.obj == nil {
			return c.invalid("strategySettings is a JSON object")
		}
	}
	keys := strategyKeys(strategy)
	if keys == nil {
		return c.invalid(fmt.Sprintf("%q is not a deployment strategy", strategy))
	}
	for k, raw := range c.obj {
		if !slices.Contains(keys, k) {
			return c.invalid(fmt.Sprintf("%q is not a setting of the %s strategy", k, strategy))
		}
		if isNull(raw) {
			return c.invalid(k + " cannot be null")
		}
	}
	return c.values()
}

// strategyKeys returns the setting keys of a strategy, nil for a strategy that is not offered.
func strategyKeys(strategy string) []string {
	switch strategy {
	case StrategyRolling:
		return []string{"max_surge", "max_unavailable"}
	case StrategyBlueGreen:
		return []string{"auto_promote", "promote_delay_seconds"}
	case StrategyCanary:
		return []string{"step_weight", "step_interval_seconds"}
	}
	return nil
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

// settingsCheck checks the values of the settings of one strategy.
type settingsCheck struct {
	op       errcode.Operation
	strategy string
	obj      map[string]json.RawMessage
}

func (c settingsCheck) invalid(msg string) error {
	return errcode.NewEntity(Type(), c.op, errcode.InvalidInput).WithMsg(msg)
}

func (c settingsCheck) values() error {
	switch c.strategy {
	case StrategyRolling:
		surge, err := c.amount("max_surge", 0.5)
		if err != nil {
			return err
		}
		unavailable, err := c.amount("max_unavailable", 0)
		if err != nil {
			return err
		}
		if surge == 0 && unavailable == 0 {
			return c.invalid("max_surge and max_unavailable cannot both be 0")
		}
	case StrategyBlueGreen:
		if raw, ok := c.obj["auto_promote"]; ok {
			var b bool
			if json.Unmarshal(raw, &b) != nil {
				return c.invalid("auto_promote is a boolean")
			}
		}
		return c.integer("promote_delay_seconds", 0, math.MaxInt32)
	case StrategyCanary:
		if err := c.integer("step_weight", 1, 100); err != nil {
			return err
		}
		return c.integer("step_interval_seconds", 0, math.MaxInt32)
	}
	return nil
}

// integer checks that the key, when present, is an integer in [lo, hi].
func (c settingsCheck) integer(key string, lo, hi int64) error {
	raw, ok := c.obj[key]
	if !ok {
		return nil
	}
	var n int64
	if json.Unmarshal(raw, &n) != nil || n < lo || n > hi {
		return c.invalid(fmt.Sprintf("%s is an integer from %d to %d", key, lo, hi))
	}
	return nil
}

// amount reads `{count: n}` or `{percent: p}` of a rolling setting and returns a value that
// is 0 only when the amount is 0. A missing key is the default percent.
func (c settingsCheck) amount(key string, defaultPercent float64) (float64, error) {
	raw, ok := c.obj[key]
	if !ok {
		return defaultPercent, nil
	}
	const msg = "max_surge and max_unavailable take exactly one of count and percent"
	var v map[string]json.RawMessage
	if json.Unmarshal(raw, &v) != nil || len(v) != 1 {
		return 0, c.invalid(msg)
	}
	if n, ok := v["count"]; ok {
		var count int32
		if json.Unmarshal(n, &count) != nil || count < 0 || isNull(n) {
			return 0, c.invalid("count is an integer of 0 or more")
		}
		return float64(count), nil
	}
	p, ok := v["percent"]
	if !ok {
		return 0, c.invalid(msg)
	}
	var f float64
	if json.Unmarshal(p, &f) != nil || isNull(p) || f < 0 || f > 1 {
		return 0, c.invalid("percent is a number from 0 to 1")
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

// TerminateInput is the input of a termination request. Force asks for the termination
// without waiting for the resources to be released.
type TerminateInput struct {
	Force bool
}

// BulkTerminateInput is the input of a partial bulk termination request.
type BulkTerminateInput struct {
	IDs   []entity.DeploymentID
	Force bool
}
