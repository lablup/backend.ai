package deployment

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// Limits of the inputs of the rows of a deployment.
const (
	MaxMountPathLength   = 1024
	MaxDefinitionPath    = 128
	MaxBootstrapLength   = 16384
	MaxMounts            = 64
	MaxSlots             = 64
	MaxSlotNameLength    = 64
	MaxPresetValues      = 256
	MaxStrategyNameLen   = 64
	maxTrafficWeightPct  = 100
	minRuleStepAndCooled = 1
	// MaxPorts is the number of ports of a revision at most.
	MaxPorts = 32
	// MaxURLPathLength is the length of the path of a health check.
	MaxURLPathLength = 1024
	maxPortNumber    = 65535
	minStatusCode    = 100
	maxStatusCode    = 599
)

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// Conflict is a request the state of the deployment refuses.
func Conflict(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.Conflict).WithMsg(msg)
}

// NotFound is a row of a deployment that does not exist.
func NotFound(op errcode.Operation) error {
	return errcode.NewEntity(Type(), op, errcode.NotFound)
}

// Validate checks what the schema cannot state: the lengths, the counts and the numbers of
// the request. The strategy and the settings are checked with CheckStrategy once the preset
// has filled the values the request left out.
func (in CreateInput) Validate() error {
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > MaxNameLength || strings.TrimSpace(in.Name) == "" {
		return invalid(errcode.Create, fmt.Sprintf("name is 1 to %d characters and not only spaces", MaxNameLength))
	}
	if err := validateFrontends(in.Frontends); err != nil {
		return err
	}
	if in.ReplicaCount != nil && *in.ReplicaCount < 0 {
		return invalid(errcode.Create, "replicaCount is 0 or more")
	}
	if in.RevisionHistoryLimit != nil && *in.RevisionHistoryLimit < 1 {
		return invalid(errcode.Create, "revisionHistoryLimit is 1 or more")
	}
	if in.Strategy != nil {
		if n := len(*in.Strategy); n < 1 || n > MaxStrategyNameLen {
			return invalid(errcode.Create, fmt.Sprintf("strategy is 1 to %d characters", MaxStrategyNameLen))
		}
	}
	if len(in.AgentIDs) > MaxAgents {
		return invalid(errcode.Create, fmt.Sprintf("agentIds takes at most %d agents", MaxAgents))
	}
	seen := make(map[entity.AgentID]bool, len(in.AgentIDs))
	for _, id := range in.AgentIDs {
		if seen[id] {
			return invalid(errcode.Create, "agentIds names an agent more than once")
		}
		seen[id] = true
	}
	return in.Revision.Validate(errcode.Create)
}

// CheckReplicaContainers refuses a replica of several containers on an execution environment
// that runs each replica it places as one container.
func CheckReplicaContainers(op errcode.Operation, size int32, oneContainer bool) error {
	if size > 1 && oneContainer {
		return invalid(op, "the execution environment of the resource group runs a replica of one container: clusterSize is 1")
	}
	return nil
}

// Validate checks the lengths, the counts and the numbers of a revision request.
func (in RevisionInput) Validate(op errcode.Operation) error {
	if in.ClusterMode != nil && *in.ClusterMode != ClusterSingleNode && *in.ClusterMode != ClusterMultiNode {
		return invalid(op, fmt.Sprintf("%q is not a cluster mode", string(*in.ClusterMode)))
	}
	if in.ClusterSize != nil && *in.ClusterSize < 1 {
		return invalid(op, "clusterSize is 1 or more")
	}
	if len(in.Slots) > MaxSlots {
		return invalid(op, fmt.Sprintf("resourceSlots takes at most %d slots", MaxSlots))
	}
	names := make(map[string]bool, len(in.Slots))
	for _, s := range in.Slots {
		if n := utf8.RuneCountInString(s.SlotName); n < 1 || n > MaxSlotNameLength {
			return invalid(op, fmt.Sprintf("a slot name is 1 to %d characters", MaxSlotNameLength))
		}
		if names[s.SlotName] {
			return invalid(op, "resourceSlots names a slot more than once")
		}
		names[s.SlotName] = true
		if q, ok := new(big.Rat).SetString(s.Quantity); !ok || q.Sign() < 0 {
			return invalid(op, "a slot quantity is a number of 0 or more")
		}
	}
	if len(in.PresetValues) > MaxPresetValues {
		return invalid(op, fmt.Sprintf("presetValues takes at most %d values", MaxPresetValues))
	}
	presets := make(map[entity.RuntimeVariantPresetID]bool, len(in.PresetValues))
	for _, v := range in.PresetValues {
		if presets[v.RuntimeVariantPresetID] {
			return invalid(op, "presetValues names a runtime variant preset more than once")
		}
		presets[v.RuntimeVariantPresetID] = true
	}
	if m := in.ModelMount; m != nil {
		if err := checkMount(op, "modelMountConfig", mountText{m.Destination, m.Subpath, m.Permission}); err != nil {
			return err
		}
		if p := m.DefinitionPath; p != nil && utf8.RuneCountInString(*p) > MaxDefinitionPath {
			return invalid(op, fmt.Sprintf("definitionPath is at most %d characters", MaxDefinitionPath))
		}
	}
	if err := in.checkPorts(op); err != nil {
		return err
	}
	if len(in.Mounts) > MaxMounts {
		return invalid(op, fmt.Sprintf("mounts takes at most %d folders", MaxMounts))
	}
	for _, m := range in.Mounts {
		if err := checkMount(op, "mounts", mountText{m.Destination, m.Subpath, m.Permission}); err != nil {
			return err
		}
	}
	if s := in.BootstrapScript; s != nil && utf8.RuneCountInString(*s) > MaxBootstrapLength {
		return invalid(op, fmt.Sprintf("bootstrapScript is at most %d characters", MaxBootstrapLength))
	}
	if g := in.TerminationGracePeriod; g != nil && *g < 0 {
		return invalid(op, "terminationGracePeriod is 0 or more")
	}
	if err := checkResourceOpts(op, in.ResourceOpts); err != nil {
		return err
	}
	if err := checkTextObject(op, "environ", in.Environ); err != nil {
		return err
	}
	return CheckEnvironNames(op, in.Environ)
}

// NamesModel reports whether the request names a model: a preset, a runtime variant, a model
// folder, a model definition or a preset value. Without one the deployment is a general one.
func (in RevisionInput) NamesModel() bool {
	return in.PresetID != nil || in.RuntimeVariantID != nil || in.ModelMount != nil || in.HasModelDefinition() || len(in.PresetValues) > 0
}

// HasModelDefinition reports whether the request gives a model definition other than null.
func (in RevisionInput) HasModelDefinition() bool {
	return len(in.ModelDefinition) > 0 && string(in.ModelDefinition) != "null"
}

// checkPorts checks the ports, and that the health check and the metrics endpoint name one
// of them.
func (in RevisionInput) checkPorts(op errcode.Operation) error {
	if len(in.Ports) > MaxPorts {
		return invalid(op, fmt.Sprintf("ports takes at most %d ports", MaxPorts))
	}
	ports := make(map[int32]bool, len(in.Ports))
	for _, p := range in.Ports {
		if p.Port < 1 || p.Port > maxPortNumber {
			return invalid(op, fmt.Sprintf("a port is 1 to %d", maxPortNumber))
		}
		if ports[p.Port] {
			return invalid(op, "ports names a port more than once")
		}
		ports[p.Port] = true
		switch p.Protocol {
		case PortTCP, PortHTTP, PortPreopen, PortVNC, PortRDP:
		default:
			return invalid(op, fmt.Sprintf("%q is not a port protocol", string(p.Protocol)))
		}
	}
	if m := in.MetricsEndpoint; m != nil {
		if !ports[m.Port] {
			return invalid(op, "the port of metricsEndpoint is not in ports")
		}
		if err := m.Check(); err != nil {
			return invalid(op, err.Error())
		}
	}
	if h := in.HealthCheck; h != nil {
		if !ports[h.Port] {
			return invalid(op, "the port of healthCheck is not in ports")
		}
		return h.check(op)
	}
	return nil
}

func (h HealthCheckInput) check(op errcode.Operation) error {
	if h.Path != nil {
		if err := checkURLPath(op, "healthCheck", *h.Path); err != nil {
			return err
		}
	}
	if h.Interval != nil && *h.Interval <= 0 {
		return invalid(op, "the interval of healthCheck is more than 0")
	}
	if h.MaxRetries != nil && *h.MaxRetries < 1 {
		return invalid(op, "the maxRetries of healthCheck is 1 or more")
	}
	if h.InitialDelay != nil && *h.InitialDelay < 0 {
		return invalid(op, "the initialDelay of healthCheck is 0 or more")
	}
	if h.MaxWaitTime != nil && *h.MaxWaitTime <= 0 {
		return invalid(op, "the maxWaitTime of healthCheck is more than 0")
	}
	if c := h.ExpectedStatusCode; c != nil && (*c <= minStatusCode || *c > maxStatusCode) {
		return invalid(op, fmt.Sprintf("the expectedStatusCode of healthCheck is %d to %d", minStatusCode+1, maxStatusCode))
	}
	return nil
}

func checkURLPath(op errcode.Operation, field, path string) error {
	if n := utf8.RuneCountInString(path); n < 1 || n > MaxURLPathLength {
		return invalid(op, fmt.Sprintf("the path of %s is 1 to %d characters", field, MaxURLPathLength))
	}
	return nil
}

// Resolve returns the health check with the values left out set to their defaults.
func (h HealthCheckInput) Resolve() HealthCheck {
	out := HealthCheck{
		Port: h.Port, Path: DefaultHealthCheckPath, Interval: DefaultHealthCheckInterval, MaxRetries: DefaultHealthCheckMaxRetries,
		InitialDelay: DefaultHealthCheckInitialDelay, MaxWaitTime: DefaultHealthCheckMaxWaitTime,
		ExpectedStatusCode: DefaultHealthCheckExpectedStatusCode,
	}
	if h.Path != nil {
		out.Path = *h.Path
	}
	if h.Interval != nil {
		out.Interval = *h.Interval
	}
	if h.MaxRetries != nil {
		out.MaxRetries = *h.MaxRetries
	}
	if h.InitialDelay != nil {
		out.InitialDelay = *h.InitialDelay
	}
	if h.MaxWaitTime != nil {
		out.MaxWaitTime = *h.MaxWaitTime
	}
	if h.ExpectedStatusCode != nil {
		out.ExpectedStatusCode = *h.ExpectedStatusCode
	}
	return out
}

// CheckEnvironNames refuses an environment with a name no kernel can be made with
// (resourceopts.EnvironNameRefusal). A revision made of a preset and a request checks the
// merged value again, so a preset saved before the rule gives it no such name.
func CheckEnvironNames(op errcode.Operation, raw []byte) error {
	if why := resourceopts.EnvironRefusal(raw); why != "" {
		return invalid(op, why)
	}
	return nil
}

// CheckResourceOpts checks the resource options of a revision made of a preset and a request:
// the rule of the request, applied again to the merged value, so a preset made before the rule
// cannot give a revision options the worker rejects.
func CheckResourceOpts(op errcode.Operation, raw []byte) error { return checkResourceOpts(op, raw) }

// checkResourceOpts checks that raw, when set, is a JSON object of text values whose only key
// is shmem with a size, the rule the worker applies when it makes the session of a replica.
func checkResourceOpts(op errcode.Operation, raw []byte) error {
	if err := checkTextObject(op, "resourceOpts", raw); err != nil {
		return err
	}
	if _, err := resourceopts.Shmem(raw); err != nil {
		return invalid(op, "resourceOpts: "+err.Error())
	}
	return nil
}

// mountText is the destination, the subpath and the permission of a mount request.
type mountText struct {
	dest, sub, perm *string
}

func checkMount(op errcode.Operation, field string, m mountText) error {
	dest, sub, perm := m.dest, m.sub, m.perm
	for _, p := range []*string{dest, sub} {
		if p != nil && utf8.RuneCountInString(*p) > MaxMountPathLength {
			return invalid(op, fmt.Sprintf("a path of %s is at most %d characters", field, MaxMountPathLength))
		}
	}
	if perm != nil && *perm != MountReadOnly && *perm != MountReadWrite {
		return invalid(op, fmt.Sprintf("%q is not a mount permission", *perm))
	}
	return nil
}

// CheckActivatable returns the error of an activation or a revision add for a deployment whose
// termination is requested.
func CheckActivatable(op errcode.Operation, desired DesiredState) error {
	if desired == DesiredTerminated {
		return Conflict(op, "the termination of the deployment is requested")
	}
	return nil
}

// Validate checks the numbers of a rule. At least one threshold is needed, the least number of
// replicas is at most the largest, and a threshold is a number.
func (in RuleInput) Validate(op errcode.Operation) error {
	if in.StepSize < minRuleStepAndCooled || in.CooldownSeconds < minRuleStepAndCooled {
		return invalid(op, "stepSize and cooldownSeconds are 1 or more")
	}
	return checkRule(op, ruleBounds{in.MinThreshold, in.MaxThreshold, in.MinReplicas, in.MaxReplicas})
}

// ruleBounds are the thresholds and the replica bounds of a rule.
type ruleBounds struct {
	minT, maxT *string
	minR, maxR *int32
}

func checkRule(op errcode.Operation, b ruleBounds) error {
	minT, maxT, minR, maxR := b.minT, b.maxT, b.minR, b.maxR
	if minT == nil && maxT == nil {
		return invalid(op, "at least one of minThreshold and maxThreshold is needed")
	}
	for _, t := range []*string{minT, maxT} {
		if t != nil {
			if _, ok := new(big.Rat).SetString(*t); !ok {
				return invalid(op, "a threshold is a number")
			}
		}
	}
	for _, r := range []*int32{minR, maxR} {
		if r != nil && *r < 0 {
			return invalid(op, "minReplicas and maxReplicas are 0 or more")
		}
	}
	if minR != nil && maxR != nil && *minR > *maxR {
		return invalid(op, "minReplicas is at most maxReplicas")
	}
	return nil
}

// Apply returns the rule with the update on it, after the checks of the creation.
func (u RuleUpdate) Apply(cur AutoScalingRule) (AutoScalingRule, error) {
	if u.MetricPresetID != nil {
		cur.MetricPresetID = *u.MetricPresetID
	}
	if u.StepSize != nil {
		cur.StepSize = *u.StepSize
	}
	if u.CooldownSeconds != nil {
		cur.CooldownSeconds = *u.CooldownSeconds
	}
	cur.MinThreshold = applyNullable(u.MinThreshold, cur.MinThreshold)
	cur.MaxThreshold = applyNullable(u.MaxThreshold, cur.MaxThreshold)
	cur.MinReplicas = applyNullable(u.MinReplicas, cur.MinReplicas)
	cur.MaxReplicas = applyNullable(u.MaxReplicas, cur.MaxReplicas)
	if cur.StepSize < minRuleStepAndCooled || cur.CooldownSeconds < minRuleStepAndCooled {
		return cur, invalid(errcode.Update, "stepSize and cooldownSeconds are 1 or more")
	}
	return cur, checkRule(errcode.Update, ruleBounds{cur.MinThreshold, cur.MaxThreshold, cur.MinReplicas, cur.MaxReplicas})
}

func applyNullable[T any](n Nullable[T], cur *T) *T {
	switch {
	case !n.Set:
		return cur
	case n.Null:
		return nil
	}
	v := n.Value
	return &v
}

// ValidateWeight checks the traffic weight of an update of a replica group.
func ValidateWeight(weight int32) error {
	if weight < 0 || weight > maxTrafficWeightPct {
		return invalid(errcode.Update, "trafficWeight is 0 to 100")
	}
	return nil
}

// WeightChange is the state a hand promotion of a replica group is checked against.
type WeightChange struct {
	Strategy string
	Settings []byte
	Desired  DesiredState
	IsTarget bool
	State    GroupState
}

// Check returns the conflict a replica group refuses a hand promotion with: the
// group is not the target group of the deployment, it is not ready, the strategy is rolling,
// or it is blue_green with auto_promote.
func (w WeightChange) Check() error {
	strategy, settings, desired, isTarget, state := w.Strategy, w.Settings, w.Desired, w.IsTarget, w.State
	switch {
	case desired == DesiredTerminated:
		return Conflict(errcode.Update, "the termination of the deployment is requested")
	case !isTarget:
		return Conflict(errcode.Update, "only the target replica group of a deployment under way takes a weight")
	case state != GroupReady:
		return Conflict(errcode.Update, "the target replica group is not ready")
	case strategy == StrategyRolling:
		return Conflict(errcode.Update, "the rolling strategy has no hand promotion")
	case strategy == StrategyBlueGreen:
		bg, err := ParseBlueGreen(settings)
		if err != nil {
			return err
		}
		if bg.AutoPromote {
			return Conflict(errcode.Update, "the blue_green strategy with auto_promote promotes by itself")
		}
	}
	return nil
}

// Strategies are the deployment strategies the server offers, with the schema of their
// settings.
func Strategies() []Strategy {
	const amount = `{"type":"object","additionalProperties":false,"properties":{"count":{"type":"integer","minimum":0},"percent":{"type":"number","minimum":0,"maximum":1}}}`
	return []Strategy{
		{Name: StrategyRolling, SettingsSchema: []byte(`{"type":"object","additionalProperties":false,"properties":{"max_surge":` + amount + `,"max_unavailable":` + amount + `}}`)},
		{Name: StrategyBlueGreen, SettingsSchema: []byte(`{"type":"object","additionalProperties":false,"properties":{"auto_promote":{"type":"boolean"},"promote_delay_seconds":{"type":"integer","minimum":0}}}`)},
		{Name: StrategyCanary, SettingsSchema: []byte(`{"type":"object","additionalProperties":false,"properties":{"step_weight":{"type":"integer","minimum":1,"maximum":100},"step_interval_seconds":{"type":"integer","minimum":0}}}`)},
	}
}

// checkTextObject checks that raw, when set, is a JSON object of text values.
func checkTextObject(op errcode.Operation, name string, raw []byte) error {
	t := strings.TrimSpace(string(raw))
	if t == "" || t == "null" {
		return nil
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(t), &obj); err != nil || obj == nil {
		return invalid(op, name+" is a JSON object")
	}
	for k, v := range obj {
		if !strings.HasPrefix(string(v), `"`) {
			return invalid(op, fmt.Sprintf("%s: the value of %q is text", name, k))
		}
	}
	return nil
}

// NotFoundMsg is NotFound with the reason.
func NotFoundMsg(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.NotFound).WithMsg(msg)
}

// MountPermissionName is the API name of a stored mount permission: read_only or read_write.
func MountPermissionName(p string) string {
	if p == MountReadOnly {
		return "read_only"
	}
	return "read_write"
}

// MountPermissionOf returns the stored mount permission of an API name, in lower case with
// underscores or in upper case; ok is false for another name.
func MountPermissionOf(name string) (string, bool) {
	switch strings.ToLower(name) {
	case "read_only":
		return MountReadOnly, true
	case "read_write":
		return MountReadWrite, true
	}
	return "", false
}

// ClusterModeName is the API name of a cluster mode: single_node or multi_node.
func ClusterModeName(m ClusterMode) string { return strings.ReplaceAll(string(m), "-", "_") }

// ClusterModeOf returns the cluster mode of an API name in lower or upper case.
func ClusterModeOf(name string) (ClusterMode, bool) {
	switch ClusterMode(strings.ReplaceAll(strings.ToLower(name), "_", "-")) {
	case ClusterSingleNode:
		return ClusterSingleNode, true
	case ClusterMultiNode:
		return ClusterMultiNode, true
	}
	return "", false
}
