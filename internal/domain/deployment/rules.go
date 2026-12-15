package deployment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// Limits of the inputs.
const (
	MaxNameLength     = 256
	MaxStrategyLength = 64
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

// Conflicts returns the conflict of an update of a deployment whose termination is requested.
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

// CheckStrategy checks a strategy and its settings: the strategy is one the server offers and
// the settings hold the keys of the strategy with values in range. A missing key takes the
// default, and a settings value of null or an empty object is the defaults.
func CheckStrategy(strategy string, settings []byte) error {
	invalid := func(msg string) error {
		return errcode.NewEntity(Type(), errcode.Update, errcode.InvalidInput).WithMsg(msg)
	}
	var obj map[string]json.RawMessage
	if t := bytes.TrimSpace(settings); len(t) > 0 && !bytes.Equal(t, []byte("null")) {
		if err := json.Unmarshal(t, &obj); err != nil {
			return invalid("strategySettings is a JSON object")
		}
	}
	allowed := map[string]bool{}
	switch strategy {
	case StrategyRolling:
		allowed["max_surge"], allowed["max_unavailable"] = true, true
	case StrategyBlueGreen:
		allowed["auto_promote"], allowed["promote_delay_seconds"] = true, true
	case StrategyCanary:
		allowed["step_weight"], allowed["step_interval_seconds"] = true, true
	default:
		return invalid(fmt.Sprintf("%q is not a deployment strategy", strategy))
	}
	for k := range obj {
		if !allowed[k] {
			return invalid(fmt.Sprintf("%q is not a setting of the %s strategy", k, strategy))
		}
	}
	return checkSettingValues(strategy, obj, invalid)
}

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
		if raw, ok := obj["promote_delay_seconds"]; ok {
			var n float64
			if json.Unmarshal(raw, &n) != nil || n < 0 {
				return invalid("promote_delay_seconds is 0 or more")
			}
		}
	case StrategyCanary:
		if raw, ok := obj["step_weight"]; ok {
			var n float64
			if json.Unmarshal(raw, &n) != nil || n < 1 || n > 100 {
				return invalid("step_weight is 1 to 100")
			}
		}
		if raw, ok := obj["step_interval_seconds"]; ok {
			var n float64
			if json.Unmarshal(raw, &n) != nil || n < 0 {
				return invalid("step_interval_seconds is 0 or more")
			}
		}
	}
	return nil
}

// surgeAmount reads `{count: n}` or `{percent: p}` of the rolling settings and returns a
// value that is 0 only when the amount is 0. A missing key is the default percent.
func surgeAmount(raw json.RawMessage, defaultPercent float64, invalid func(string) error) (float64, error) {
	if raw == nil {
		return defaultPercent, nil
	}
	var v struct {
		Count   *int     `json:"count"`
		Percent *float64 `json:"percent"`
	}
	if json.Unmarshal(raw, &v) != nil || (v.Count == nil) == (v.Percent == nil) {
		return 0, invalid("max_surge and max_unavailable take exactly one of count and percent")
	}
	if v.Count != nil {
		if *v.Count < 0 {
			return 0, invalid("count is 0 or more")
		}
		return float64(*v.Count), nil
	}
	if *v.Percent < 0 || *v.Percent > 1 {
		return 0, invalid("percent is 0 to 1")
	}
	return *v.Percent, nil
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
