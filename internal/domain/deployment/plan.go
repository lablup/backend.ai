package deployment

import (
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

// TargetCount is the replica count the worker aims at: the count auto scaling decided, or the
// count the user set.
func TargetCount(replicaCount int32, desired *int32) int32 {
	if desired != nil {
		return *desired
	}
	return replicaCount
}

// Counts are the replica counts a replica group aims at, by revision.
type Counts struct {
	Current int32
	Target  int32
}

// RollingStepInput is what the next step of a rolling deployment depends on.
type RollingStepInput struct {
	// Replicas is the replica count of the deployment (TargetCount).
	Replicas int32
	// Surge and Unavailable are the settings as counts for Replicas.
	Surge       int32
	Unavailable int32
	// HasCurrent tells that the replica group has a current revision; the first deployment
	// of a deployment has none.
	HasCurrent bool
	// LiveCurrent is the number of live replicas of the current revision.
	LiveCurrent int32
	// Target is the count the group aims at for the target revision now.
	Target int32
}

// NextRollingCounts returns the counts of the next step, to compute once the replicas of
// the last step are in place: the current side shrinks by at most what Unavailable allows
// and the target side grows by at most what Surge allows.
func NextRollingCounts(in RollingStepInput) Counts {
	var current int32
	if in.HasCurrent {
		current = min(in.LiveCurrent, max(0, (in.Replicas-in.Unavailable)-in.Target))
	}
	target := min(in.Replicas, max(in.Target, (in.Replicas+in.Surge)-current))
	return Counts{Current: current, Target: target}
}

// ScaleInput is what the scaling of one replica group depends on: the counts it aims at and
// the replicas that are live (creating, or running and not ending) by revision.
type ScaleInput struct {
	Want Counts
	Live Counts
	// FillCurrent tells that the current side is filled when it falls short: it is not
	// while the group deploys toward a target revision.
	FillCurrent bool
	// HasTarget tells that the group has a target revision to fill.
	HasTarget bool
}

// ScalePlan is the number of replicas to create and to stop for each revision.
type ScalePlan struct {
	CreateCurrent int32
	CreateTarget  int32
	StopCurrent   int32
	StopTarget    int32
	// StopUndeclared is the number of replicas of the current revision to stop among those that
	// did not declare its ports. StopCurrent then counts the ones that did.
	StopUndeclared int32
}

// IsEmpty reports whether the plan changes nothing.
func (p ScalePlan) IsEmpty() bool { return p == ScalePlan{} }

// PlanScale returns what to create and what to stop so the live counts reach the wanted ones.
func PlanScale(in ScaleInput) ScalePlan {
	var p ScalePlan
	switch {
	case in.Live.Current < in.Want.Current && in.FillCurrent:
		p.CreateCurrent = in.Want.Current - in.Live.Current
	case in.Live.Current > in.Want.Current:
		p.StopCurrent = in.Live.Current - in.Want.Current
	}
	switch {
	case in.Live.Target < in.Want.Target && in.HasTarget:
		p.CreateTarget = in.Want.Target - in.Live.Target
	case in.Live.Target > in.Want.Target:
		p.StopTarget = in.Live.Target - in.Want.Target
	}
	return p
}

// ReplaceInput is what the replacement of the replicas of a revision that did not declare its
// ports depends on. A replica is live while it is creating or running, and serving while it is
// running and takes traffic.
type ReplaceInput struct {
	// Want is the replica count of the group.
	Want int32
	// Surge and Unavailable are the rolling settings as counts for Want.
	Surge       int32
	Unavailable int32
	// Live and Serving count the replicas of the revision; Undeclared and UndeclaredServing are
	// those of them that did not declare the ports.
	Live              int32
	Serving           int32
	Undeclared        int32
	UndeclaredServing int32
}

// PlanReplace returns the next step of the replacement: it stops the undeclared replicas that do
// not serve, and as many serving ones as leave Want-Unavailable serving, and creates declared
// ones up to Want, with at most Want+Surge live. When Surge and Unavailable are both 0, as after
// rounding, Unavailable is 1, as for a Kubernetes Deployment.
func PlanReplace(in ReplaceInput) ScalePlan {
	if in.Surge == 0 && in.Unavailable == 0 {
		in.Unavailable = 1
	}
	declared := in.Live - in.Undeclared
	surplus := max(0, declared-in.Want)
	declared -= surplus
	serving := min(in.Serving-in.UndeclaredServing, declared)
	spare := serving + in.UndeclaredServing - max(0, in.Want-in.Unavailable)
	stop := in.Undeclared - in.UndeclaredServing + max(0, min(spare, in.UndeclaredServing))
	room := in.Want + in.Surge - declared - (in.Undeclared - stop)
	return ScalePlan{
		CreateCurrent:  max(0, min(room, in.Want-declared)),
		StopCurrent:    surplus,
		StopUndeclared: stop,
	}
}

// TrafficInput is what the move of the traffic to the target replica group of a blue_green or
// canary deployment depends on.
type TrafficInput struct {
	Strategy string
	Settings []byte
	// Weight is the traffic weight of the target replica group.
	Weight int32
	// ReadyFor is the time since the target group became ready.
	ReadyFor time.Duration
	// SinceChange is the time since the weight of the target group was applied to the addresses
	// of the deployment, or since it became ready when the weight has not changed.
	SinceChange time.Duration
}

// TrafficPlan is the next weight of the target replica group.
type TrafficPlan struct {
	// Weight is the weight of the target group; the primary group takes the rest.
	Weight int32
	// Changed tells that Weight differs from the input.
	Changed bool
	// Switch tells that the target group takes all the traffic, so it becomes the primary
	// group.
	Switch bool
}

// PlanTraffic returns the weight of the target group. A target group at the full weight
// switches. blue_green with auto_promote takes all the traffic once the delay has passed after
// the group became ready, and without it waits for the user to set the weight. canary adds
// step_weight each step_interval_seconds.
func PlanTraffic(in TrafficInput) (TrafficPlan, error) {
	plan := TrafficPlan{Weight: in.Weight}
	if in.Weight >= MaxTrafficWeight {
		plan.Switch = true
		return plan, nil
	}
	switch in.Strategy {
	case StrategyBlueGreen:
		s, err := ParseBlueGreen(in.Settings)
		if err != nil {
			return plan, err
		}
		if s.AutoPromote && in.ReadyFor >= s.PromoteDelay {
			plan.Weight = MaxTrafficWeight
		}
	case StrategyCanary:
		s, err := ParseCanary(in.Settings)
		if err != nil {
			return plan, err
		}
		if in.SinceChange >= s.StepInterval {
			plan.Weight = min(MaxTrafficWeight, in.Weight+s.StepWeight)
		}
	case StrategyRolling:
	default:
		return plan, fmt.Errorf("%q is not a deployment strategy", in.Strategy)
	}
	plan.Changed = plan.Weight != in.Weight
	plan.Switch = plan.Weight >= MaxTrafficWeight
	return plan, nil
}

// ScaleRule is an auto scaling rule of a deployment.
type ScaleRule struct {
	ID             uuid.UUID
	MetricPresetID entity.MetricPresetID
	MinThreshold   *float64
	MaxThreshold   *float64
	StepSize       int32
	MinReplicas    *int32
	MaxReplicas    *int32
}

// Decide returns the replica count after the rule reads value, and whether it differs from
// current. A value over max_threshold adds step_size up to max_replicas, a value under
// min_threshold removes step_size down to min_replicas, and 0 at the least.
func (r ScaleRule) Decide(current int32, value float64) (int32, bool) {
	next := current
	switch {
	case r.MaxThreshold != nil && value > *r.MaxThreshold:
		next = current + r.StepSize
		if r.MaxReplicas != nil {
			next = min(next, *r.MaxReplicas)
		}
		next = max(next, current)
	case r.MinThreshold != nil && value < *r.MinThreshold:
		next = max(0, current-r.StepSize)
		if r.MinReplicas != nil {
			next = max(next, *r.MinReplicas)
		}
		next = min(next, current)
	}
	return next, next != current
}
