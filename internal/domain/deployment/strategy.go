package deployment

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"
)

// Defaults of the strategy settings.
const (
	defaultSurgePercent     = 0.5
	defaultUnavailablePct   = 0.0
	defaultAutoPromote      = false
	defaultPromoteDelaySecs = 0
	defaultStepWeight       = 20
	defaultStepIntervalSecs = 0
)

// Amount is a rolling setting: a count, or a fraction of the target replica count.
type Amount struct {
	Count   int32
	Percent float64
	// ByCount tells that Count is set and Percent is not.
	ByCount bool
}

// Surge returns the amount for a target replica count of n, rounded up.
func (a Amount) Surge(n int32) int32 {
	if a.ByCount {
		return a.Count
	}
	return int32(math.Ceil(a.Percent * float64(n)))
}

// Unavailable returns the amount for a target replica count of n, rounded down.
func (a Amount) Unavailable(n int32) int32 {
	if a.ByCount {
		return a.Count
	}
	return int32(math.Floor(a.Percent * float64(n)))
}

// Rolling is the settings of the rolling strategy.
type Rolling struct {
	MaxSurge       Amount
	MaxUnavailable Amount
}

// BlueGreen is the settings of the blue_green strategy.
type BlueGreen struct {
	AutoPromote  bool
	PromoteDelay time.Duration
}

// Canary is the settings of the canary strategy.
type Canary struct {
	StepWeight   int32
	StepInterval time.Duration
}

// rawAmount is the JSON of an Amount: exactly one of the keys.
type rawAmount struct {
	Count   *int32   `json:"count"`
	Percent *float64 `json:"percent"`
}

func (r rawAmount) amount(def float64) Amount {
	switch {
	case r.Count != nil:
		return Amount{Count: *r.Count, ByCount: true}
	case r.Percent != nil:
		return Amount{Percent: *r.Percent}
	}
	return Amount{Percent: def}
}

// ParseRolling reads the settings of the rolling strategy; a missing key takes its default.
// The API checks the settings (CheckStrategy), so a value out of range is not checked again.
func ParseRolling(settings []byte) (Rolling, error) {
	type rawRolling struct {
		MaxSurge       *rawAmount `json:"max_surge"`
		MaxUnavailable *rawAmount `json:"max_unavailable"`
	}
	raw, err := decodeSettings[rawRolling](settings)
	if err != nil {
		return Rolling{}, err
	}
	out := Rolling{MaxSurge: Amount{Percent: defaultSurgePercent}, MaxUnavailable: Amount{Percent: defaultUnavailablePct}}
	if raw.MaxSurge != nil {
		out.MaxSurge = raw.MaxSurge.amount(defaultSurgePercent)
	}
	if raw.MaxUnavailable != nil {
		out.MaxUnavailable = raw.MaxUnavailable.amount(defaultUnavailablePct)
	}
	return out, nil
}

// ParseBlueGreen reads the settings of the blue_green strategy.
func ParseBlueGreen(settings []byte) (BlueGreen, error) {
	type rawBlueGreen struct {
		AutoPromote         *bool  `json:"auto_promote"`
		PromoteDelaySeconds *int32 `json:"promote_delay_seconds"`
	}
	raw, err := decodeSettings[rawBlueGreen](settings)
	if err != nil {
		return BlueGreen{}, err
	}
	out := BlueGreen{AutoPromote: defaultAutoPromote, PromoteDelay: defaultPromoteDelaySecs * time.Second}
	if raw.AutoPromote != nil {
		out.AutoPromote = *raw.AutoPromote
	}
	if raw.PromoteDelaySeconds != nil {
		out.PromoteDelay = time.Duration(*raw.PromoteDelaySeconds) * time.Second
	}
	return out, nil
}

// ParseCanary reads the settings of the canary strategy.
func ParseCanary(settings []byte) (Canary, error) {
	type rawCanary struct {
		StepWeight          *int32 `json:"step_weight"`
		StepIntervalSeconds *int32 `json:"step_interval_seconds"`
	}
	raw, err := decodeSettings[rawCanary](settings)
	if err != nil {
		return Canary{}, err
	}
	out := Canary{StepWeight: defaultStepWeight, StepInterval: defaultStepIntervalSecs * time.Second}
	if raw.StepWeight != nil {
		out.StepWeight = *raw.StepWeight
	}
	if raw.StepIntervalSeconds != nil {
		out.StepInterval = time.Duration(*raw.StepIntervalSeconds) * time.Second
	}
	return out, nil
}

func decodeSettings[T any](settings []byte) (T, error) {
	var out T
	t := bytes.TrimSpace(settings)
	if len(t) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(t, &out); err != nil {
		return out, fmt.Errorf("read the strategy settings: %w", err)
	}
	return out, nil
}
