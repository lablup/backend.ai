package recipe

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"math"
	"slices"
)

// settingRules returns, for each deployment strategy, the check of each of its settings. It
// repeats deployment.CheckStrategy.
func settingRules() map[string]map[string]func(jsontext.Value) bool {
	seconds := integerIn(0, math.MaxInt32)
	return map[string]map[string]func(jsontext.Value) bool{
		"rolling": {"max_surge": isAmount, "max_unavailable": isAmount},
		"blue_green": {
			"auto_promote":          func(v jsontext.Value) bool { return v.Kind() == 't' || v.Kind() == 'f' },
			"promote_delay_seconds": seconds,
		},
		"canary": {"step_weight": integerIn(1, maxCanaryWeight), "step_interval_seconds": seconds},
	}
}

func integerIn(low, high int64) func(jsontext.Value) bool {
	return func(v jsontext.Value) bool {
		var n int64
		return v.Kind() == '0' && json.Unmarshal(v, &n) == nil && n >= low && n <= high
	}
}

// isAmount reports whether v is `{"count": n}` or `{"percent": p}`.
func isAmount(v jsontext.Value) bool {
	var amount map[string]jsontext.Value
	if json.Unmarshal(v, &amount) != nil || len(amount) != 1 {
		return false
	}
	if n, ok := amount["count"]; ok {
		return integerIn(0, math.MaxInt32)(n)
	}
	var percent float64
	p := amount["percent"]
	return p.Kind() == '0' && json.Unmarshal(p, &percent) == nil && percent >= 0 && percent <= 1
}

// isZero reports whether the amount of a rolling setting is 0; a missing one is fallback.
func isZero(v jsontext.Value, fallback float64) bool {
	if v == nil {
		return fallback == 0
	}
	var amount map[string]float64
	return json.Unmarshal(v, &amount) == nil && amount["count"] == 0 && amount["percent"] == 0
}

// strategy checks a strategy and its settings. Without a strategy, which the request or
// another part of the recipe may give, the settings are those of any one strategy.
func (c *checker) strategy(name *string, settings jsontext.Value) {
	rules := settingRules()
	names := slices.Sorted(maps.Keys(rules))
	if name != nil {
		_, offered := rules[*name]
		c.require(offered, fmt.Sprintf("%q is not a deployment strategy", *name))
		names = []string{*name}
	}
	var values map[string]jsontext.Value
	if settings == nil || json.Unmarshal(settings, &values) != nil {
		return
	}
	fits := slices.ContainsFunc(names, func(strategy string) bool {
		for key, value := range values {
			check, ok := rules[strategy][key]
			if !ok || !check(value) {
				return false
			}
		}
		return strategy != "rolling" ||
			!isZero(values["max_surge"], defaultMaxSurge) || !isZero(values["max_unavailable"], 0)
	})
	c.require(fits, "strategySettings does not fit the strategy")
}
