package schedulingprofile

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// The limits of the columns and the inputs.
const (
	MaxNameLength   = 256
	MaxTierValue    = 100
	MaxWeights      = 100
	MaxSlotNameSize = 64
	// maxWeightWholeDigits and weightScale are the digits of numeric(10,4).
	maxWeightWholeDigits = 6
	weightScale          = 4
)

// Changes are the settings of a create and an update. A nil field is left out: a create
// takes the default of the column and an update keeps the value.
type Changes struct {
	Scheduler                            *string
	SchedulerSettings                    *entityext.Settings
	AgentSelector                        *string
	AgentSelectorSettings                *entityext.Settings
	PendingTimeoutSeconds                *float64
	AllowFractionalResourceFragmentation *bool
	DefaultTier                          *int
	DefaultPriority                      *int
	DefaultIsPreemptible                 *bool
	DefaultAgentSelectionPolicy          *AgentSelectionPolicy
	CudaShareUnitMemory                  *int64
	HandlerOptions                       *entityext.Settings
	Preemption                           PreemptionChanges
	FairShare                            FairShareChanges
	Deployment                           DeploymentChanges
}

// PreemptionChanges are the preemption settings to set.
type PreemptionChanges struct {
	Enabled           *bool
	Order             *PreemptionOrder
	Mode              *PreemptionMode
	MinRuntimeSeconds *float64
	VictimScope       *VictimScope
}

// FairShareChanges are the fair share settings to set. The weights of the slots are replaced
// by ReplaceWeights.
type FairShareChanges struct {
	HalfLifeDays  *int
	LookbackDays  *int
	DefaultWeight *string
}

// DeploymentChanges are the deployment settings to set. A nil RouteCleanupTargetStatuses is
// left out.
type DeploymentChanges struct {
	DefaultAgentSelectionPolicy    *AgentSelectionPolicy
	DefaultDeployingTimeoutSeconds *int
	RouteCleanupTargetStatuses     []RouteHealthStatus
}

// CreateInput is the input of a create.
type CreateInput struct {
	Name string
	Changes
}

// UpdateInput is the input of an update. A field left out stays.
type UpdateInput struct {
	Name *string
	Changes
}

// UpdateItem is one profile of a partial bulk update. It has no ItemID and ItemInput: UpdateInput.Validate
// takes the kinds and the profile, so the store wraps it for standard.
type UpdateItem struct {
	ID    entity.SchedulingProfileID
	Input UpdateInput
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.isEmpty()
}

func (c Changes) isEmpty() bool {
	return c.Scheduler == nil && c.SchedulerSettings == nil && c.AgentSelector == nil && c.AgentSelectorSettings == nil &&
		c.PendingTimeoutSeconds == nil && c.AllowFractionalResourceFragmentation == nil && c.DefaultTier == nil &&
		c.DefaultPriority == nil && c.DefaultIsPreemptible == nil && c.DefaultAgentSelectionPolicy == nil &&
		c.CudaShareUnitMemory == nil && c.HandlerOptions == nil && c.Preemption == (PreemptionChanges{}) &&
		c.FairShare == (FairShareChanges{}) && c.Deployment.isEmpty()
}

func (d DeploymentChanges) isEmpty() bool {
	return d.DefaultAgentSelectionPolicy == nil && d.DefaultDeployingTimeoutSeconds == nil && d.RouteCleanupTargetStatuses == nil
}

// SchedulerName is the scheduler a create gives the profile.
func (in CreateInput) SchedulerName() string {
	if in.Scheduler != nil {
		return *in.Scheduler
	}
	return DefaultScheduler
}

// AgentSelectorName is the agent selector a create gives the profile.
func (in CreateInput) AgentSelectorName() string {
	if in.AgentSelector != nil {
		return *in.AgentSelector
	}
	return DefaultAgentSelector
}

// Validate checks the input against the registered kinds. A kind that is not registered or
// is turned off, and settings the kind does not take, are invalid input.
func (in CreateInput) Validate(k Kinds) error {
	if err := checkName(errcode.Create, in.Name); err != nil {
		return err
	}
	if err := in.validate(errcode.Create); err != nil {
		return err
	}
	scheduler := kindCheck{op: errcode.Create, to: in.SchedulerName(), settings: in.SchedulerSettings}
	if err := checkKind(k.Schedulers, scheduler); err != nil {
		return err
	}
	return checkKind(k.AgentSelectors, kindCheck{op: errcode.Create, to: in.AgentSelectorName(), settings: in.AgentSelectorSettings})
}

// Validate checks the input against the registered kinds and the profile it changes. A change
// of the kind checks the settings the profile holds against the new kind when the input sends
// none.
func (in UpdateInput) Validate(k Kinds, cur Profile) error {
	if in.Name != nil {
		if err := checkName(errcode.Update, *in.Name); err != nil {
			return err
		}
	}
	if err := in.validate(errcode.Update); err != nil {
		return err
	}
	scheduler := kindChange{name: in.Scheduler, settings: in.SchedulerSettings}
	if err := checkChange(k.Schedulers, scheduler, kindCurrent{name: cur.Scheduler, settings: cur.SchedulerSettings}); err != nil {
		return err
	}
	selector := kindChange{name: in.AgentSelector, settings: in.AgentSelectorSettings}
	return checkChange(k.AgentSelectors, selector, kindCurrent{name: cur.AgentSelector, settings: cur.AgentSelectorSettings})
}

// kindChange is the kind and the settings a write sets on one slot (the scheduler or the agent
// selector). A nil field is left out.
type kindChange struct {
	name     *string
	settings *entityext.Settings
}

// kindCurrent is the kind and the settings the profile holds.
type kindCurrent struct {
	name     string
	settings entityext.Settings
}

// checkChange checks the kind and the settings an update gives one slot. The kind of the
// profile that stays, with settings that stay, is not checked again.
func checkChange[S any](reg *entityext.Registry[S], in kindChange, cur kindCurrent) error {
	if in.name == nil && in.settings == nil {
		return nil
	}
	to := cur.name
	if in.name != nil {
		to = *in.name
	}
	use := cur.settings
	if in.settings != nil {
		use = *in.settings
	}
	from := cur.name
	return checkKind(reg, kindCheck{op: errcode.Update, from: &from, to: to, settings: &use})
}

// kindCheck is what checkKind checks. from is nil for a create.
type kindCheck struct {
	op       errcode.Operation
	from     *string
	to       string
	settings *entityext.Settings
}

// checkKind checks that the kind is registered, enabled for a change to it, and takes the
// settings.
func checkKind[S any](reg *entityext.Registry[S], in kindCheck) error {
	to, err := entityext.ParseName(in.to)
	if err != nil {
		return invalid(in.op, fmt.Sprintf("%q is not a registered %s", in.to, kindLabel(reg.Kind())))
	}
	var from *entityext.Name
	if in.from != nil {
		n := entityext.Name(*in.from)
		from = &n
	}
	if err := reg.CheckChange(from, to, false); err != nil {
		return err
	}
	raw := []byte(`{}`)
	if in.settings != nil {
		raw = in.settings.JSON()
	}
	_, err = reg.Validate(in.op, to, raw, nil)
	return err
}

func kindLabel(k entityext.Kind) string {
	return strings.ReplaceAll(string(k), "_", " ")
}

func (c Changes) validate(op errcode.Operation) error {
	if t := c.PendingTimeoutSeconds; t != nil && !(*t >= 0) {
		return invalid(op, "pendingTimeoutSeconds must be 0 or more")
	}
	if t := c.DefaultTier; t != nil && (*t < 0 || *t > MaxTierValue) {
		return invalid(op, fmt.Sprintf("defaultTier must be between 0 and %d", MaxTierValue))
	}
	if p := c.DefaultAgentSelectionPolicy; p != nil && !validPolicy(*p) {
		return invalid(op, fmt.Sprintf("%q is not an agent selection policy", string(*p)))
	}
	if m := c.CudaShareUnitMemory; m != nil && *m < 1 {
		return invalid(op, "cudaShareUnitMemory must be 1 byte or more")
	}
	if err := c.Preemption.validate(op); err != nil {
		return err
	}
	if err := c.FairShare.validate(op); err != nil {
		return err
	}
	return c.Deployment.validate(op)
}

func (p PreemptionChanges) validate(op errcode.Operation) error {
	switch {
	case p.Order != nil && !slices.Contains([]PreemptionOrder{OrderOldest, OrderNewest, OrderFewestSessions, OrderSmallestResources}, *p.Order):
		return invalid(op, fmt.Sprintf("%q is not a preemption order", string(*p.Order)))
	case p.Mode != nil && !slices.Contains([]PreemptionMode{ModeTerminate, ModeReschedule}, *p.Mode):
		return invalid(op, fmt.Sprintf("%q is not a preemption mode", string(*p.Mode)))
	case p.VictimScope != nil && !slices.Contains([]VictimScope{ScopeUser, ScopeProject, ScopeDomain, ScopeResourceGroup}, *p.VictimScope):
		return invalid(op, fmt.Sprintf("%q is not a preemption victim scope", string(*p.VictimScope)))
	case p.MinRuntimeSeconds != nil && !(*p.MinRuntimeSeconds >= 0):
		return invalid(op, "preemption minRuntimeSeconds must be 0 or more")
	}
	return nil
}

func (f FairShareChanges) validate(op errcode.Operation) error {
	switch {
	case f.HalfLifeDays != nil && *f.HalfLifeDays < 1:
		return invalid(op, "fairShare halfLifeDays must be 1 or more")
	case f.LookbackDays != nil && *f.LookbackDays < 1:
		return invalid(op, "fairShare lookbackDays must be 1 or more")
	case f.DefaultWeight != nil:
		return checkWeight(op, "fairShare defaultWeight", *f.DefaultWeight)
	}
	return nil
}

func (d DeploymentChanges) validate(op errcode.Operation) error {
	if p := d.DefaultAgentSelectionPolicy; p != nil && !validPolicy(*p) {
		return invalid(op, fmt.Sprintf("%q is not an agent selection policy", string(*p)))
	}
	if t := d.DefaultDeployingTimeoutSeconds; t != nil && *t < 1 {
		return invalid(op, "deployment defaultDeployingTimeoutSeconds must be 1 or more")
	}
	for i, s := range d.RouteCleanupTargetStatuses {
		if !slices.Contains([]RouteHealthStatus{RouteNotChecked, RouteHealthy, RouteUnhealthy, RouteDegraded}, s) {
			return invalid(op, fmt.Sprintf("%q is not a route health status", string(s)))
		}
		if slices.Contains(d.RouteCleanupTargetStatuses[:i], s) {
			return invalid(op, fmt.Sprintf("route health status %q is named twice", string(s)))
		}
	}
	return nil
}

func validPolicy(p AgentSelectionPolicy) bool {
	return p == PolicyStrict || p == PolicyPreferred
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, outside 1 to %d", n, MaxNameLength))
	}
	return nil
}

// checkWeight checks a weight: a decimal more than 0 that numeric(10,4) holds.
func checkWeight(op errcode.Operation, what, s string) error {
	whole, frac, ok := strings.Cut(strings.TrimPrefix(s, "+"), ".")
	digits := func(v string) bool { return strings.Trim(v, "0123456789") == "" }
	switch {
	case s == "" || !digits(whole) || !digits(frac) || (whole == "" && frac == ""):
		return invalid(op, what+" is not a decimal number")
	case len(strings.TrimLeft(whole, "0")) > maxWeightWholeDigits || (ok && len(frac) > weightScale):
		return invalid(op, fmt.Sprintf("%s has more than %d digits before or %d after the decimal point", what, maxWeightWholeDigits, weightScale))
	case strings.Trim(whole+frac, "0") == "":
		return invalid(op, what+" must be more than 0")
	}
	return nil
}

// ReplaceWeightsInput is the input of a replacement of the slot weights of the fair share.
type ReplaceWeightsInput struct {
	Weights []Weight
}

// Validate checks the input: at most MaxWeights weights, a slot at most once, a weight more
// than 0.
func (in ReplaceWeightsInput) Validate() error {
	if len(in.Weights) > MaxWeights {
		return invalid(errcode.Update, fmt.Sprintf("%d weights are given, over the limit %d", len(in.Weights), MaxWeights))
	}
	for i, w := range in.Weights {
		if n := utf8.RuneCountInString(w.SlotName); n < 1 || n > MaxSlotNameSize {
			return invalid(errcode.Update, fmt.Sprintf("a slot name has %d characters, outside 1 to %d", n, MaxSlotNameSize))
		}
		if slices.ContainsFunc(in.Weights[:i], func(o Weight) bool { return o.SlotName == w.SlotName }) {
			return invalid(errcode.Update, fmt.Sprintf("slot %q is named twice", w.SlotName))
		}
		if err := checkWeight(errcode.Update, fmt.Sprintf("the weight of slot %q", w.SlotName), w.Weight); err != nil {
			return err
		}
	}
	return nil
}

func invalid(op errcode.Operation, msg string) *errcode.Error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// UnknownSlot is the error of a weight that names a slot no resource slot type has.
func UnknownSlot(name string) error {
	return invalid(errcode.Update, fmt.Sprintf("slot %q is not a resource slot type", name))
}

// PurgeDefaultBlocked is the conflict of a purge of the default profile.
func PurgeDefaultBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("the default scheduling profile cannot be purged")
}

// PurgeBlocked is the conflict of a purge of a profile that a resource group still uses.
func PurgeBlocked() error {
	return errcode.NewEntity(Type(), errcode.Purge, errcode.Conflict).
		WithMsg("a resource group still uses the scheduling profile")
}
