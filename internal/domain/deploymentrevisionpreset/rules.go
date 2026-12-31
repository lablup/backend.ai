package deploymentrevisionpreset

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// MaxNameLength is the size of the `deployment_revision_presets.name` column in characters.
const MaxNameLength = 256

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// MaxStrategySettingsBytes is the size limit of the strategy settings.
const MaxStrategySettingsBytes = 8192

// RankStep is what a new preset adds to the largest rank of its runtime variant.
const RankStep = 100

// MaxIngressFrontends is the number of ingress frontends a preset lists at most.
const MaxIngressFrontends = 100

// maxQuantityDigits is the number of digits before the point of a numeric(24,6).
const maxQuantityDigits = 18

// maxQuantityFraction is the number of digits after the point of a numeric(24,6).
const maxQuantityFraction = 6

// DefaultsInput is the deployment defaults of a create. A nil field takes the default.
type DefaultsInput struct {
	// IngressFrontends is nil when not specified and empty for none.
	IngressFrontends     []IngressFrontend
	ReplicaCount         *int32
	RevisionHistoryLimit *int32
	Strategy             *string
	// StrategySettings is a JSON object; nil is an empty object.
	StrategySettings json.RawMessage
}

// CreateInput is the input of a create. The rank is not an input.
type CreateInput struct {
	RuntimeVariantID entity.RuntimeVariantID
	Name             string
	Description      *string
	ImageID          entity.ImageID
	ClusterMode      *ClusterMode
	ClusterSize      *int32
	// ResourceOpts and Environ are JSON objects of text values; nil is an empty object.
	ResourceOpts    json.RawMessage
	Slots           []Slot
	StartupCommand  *string
	BootstrapScript *string
	Environ         json.RawMessage
	ModelDefinition json.RawMessage
	Values          []Value
	Defaults        DefaultsInput
}

// EffectiveStrategy returns the strategy and the settings the row is created with.
func (in CreateInput) EffectiveStrategy() (string, json.RawMessage) {
	strategy := StrategyRolling
	if in.Defaults.Strategy != nil {
		strategy = *in.Defaults.Strategy
	}
	settings := in.Defaults.StrategySettings
	if len(bytes.TrimSpace(settings)) == 0 {
		settings = json.RawMessage(`{}`)
	}
	return strategy, settings
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	op := errcode.Create
	if err := checkName(op, in.Name); err != nil {
		return err
	}
	if in.ClusterMode != nil {
		if err := checkClusterMode(op, *in.ClusterMode); err != nil {
			return err
		}
	}
	if in.ClusterSize != nil && *in.ClusterSize < 1 {
		return invalid(op, "cluster size is 1 or more")
	}
	if err := checkResourceOpts(op, in.ResourceOpts); err != nil {
		return err
	}
	if err := checkEnviron(op, in.Environ); err != nil {
		return err
	}
	if err := checkSlots(op, in.Slots); err != nil {
		return err
	}
	if err := checkModelDefinition(op, in.ModelDefinition); err != nil {
		return err
	}
	if err := checkValues(op, in.Values); err != nil {
		return err
	}
	d := in.Defaults
	if err := checkIngressFrontends(op, d.IngressFrontends); err != nil {
		return err
	}
	if d.ReplicaCount != nil && *d.ReplicaCount < 0 {
		return invalid(op, "replica count is 0 or more")
	}
	if d.RevisionHistoryLimit != nil && *d.RevisionHistoryLimit < 1 {
		return invalid(op, "revision history limit is 1 or more")
	}
	return CheckStrategySettingsSize(op, in.Defaults.StrategySettings)
}

// UpdateDefaults is the deployment defaults of an update. A field left out stays.
type UpdateDefaults struct {
	// IngressFrontends replaces the stored list; null makes it not specified.
	IngressFrontends     patch.Value[[]IngressFrontend]
	ReplicaCount         *int32
	RevisionHistoryLimit patch.Value[int32]
	Strategy             *string
	// StrategySettings is a JSON object; nil leaves the settings as they are.
	StrategySettings json.RawMessage
}

// UpdateInput is the input of an update. A field left out stays. The runtime variant is not
// changed. The slots, the values, the environ and the resource options that are given replace
// the stored ones as a whole; an empty slice or object clears them.
type UpdateInput struct {
	Name            *string
	Rank            *int32
	Description     patch.Value[string]
	ImageID         *entity.ImageID
	ClusterMode     *ClusterMode
	ClusterSize     *int32
	ResourceOpts    json.RawMessage
	Slots           []Slot
	StartupCommand  patch.Value[string]
	BootstrapScript patch.Value[string]
	Environ         json.RawMessage
	ModelDefinition patch.Value[json.RawMessage]
	Values          []Value
	Defaults        UpdateDefaults
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	d := in.Defaults
	return in.Name == nil && in.Rank == nil && in.Description.IsOmitted() && in.ImageID == nil &&
		in.ClusterMode == nil && in.ClusterSize == nil && in.ResourceOpts == nil && in.Slots == nil &&
		in.StartupCommand.IsOmitted() && in.BootstrapScript.IsOmitted() && in.Environ == nil &&
		in.ModelDefinition.IsOmitted() && in.Values == nil && d.IngressFrontends.IsOmitted() &&
		d.ReplicaCount == nil && d.RevisionHistoryLimit.IsOmitted() && d.Strategy == nil && d.StrategySettings == nil
}

// ChangesStrategy reports whether the input sets the strategy or its settings.
func (in UpdateInput) ChangesStrategy() bool {
	return in.Defaults.Strategy != nil || in.Defaults.StrategySettings != nil
}

// EffectiveStrategy returns the strategy and the settings the row has after the update: the
// input where it sets them, the current ones where it does not.
func (in UpdateInput) EffectiveStrategy(current string, settings json.RawMessage) (string, json.RawMessage) {
	if in.Defaults.Strategy != nil {
		current = *in.Defaults.Strategy
	}
	if in.Defaults.StrategySettings != nil {
		settings = in.Defaults.StrategySettings
	}
	return current, settings
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	op := errcode.Update
	if in.Name != nil {
		if err := checkName(op, *in.Name); err != nil {
			return err
		}
	}
	if in.ClusterMode != nil {
		if err := checkClusterMode(op, *in.ClusterMode); err != nil {
			return err
		}
	}
	if in.ClusterSize != nil && *in.ClusterSize < 1 {
		return invalid(op, "cluster size is 1 or more")
	}
	if in.ResourceOpts != nil {
		if err := checkResourceOpts(op, in.ResourceOpts); err != nil {
			return err
		}
	}
	if in.Environ != nil {
		if err := checkEnviron(op, in.Environ); err != nil {
			return err
		}
	}
	if err := checkSlots(op, in.Slots); err != nil {
		return err
	}
	if raw, ok := in.ModelDefinition.Get(); ok {
		if err := checkModelDefinition(op, raw); err != nil {
			return err
		}
	}
	if err := checkValues(op, in.Values); err != nil {
		return err
	}
	d := in.Defaults
	if list, ok := d.IngressFrontends.Get(); ok {
		if err := checkIngressFrontends(op, list); err != nil {
			return err
		}
	}
	if d.ReplicaCount != nil && *d.ReplicaCount < 0 {
		return invalid(op, "replica count is 0 or more")
	}
	if v, ok := d.RevisionHistoryLimit.Get(); ok && v < 1 {
		return invalid(op, "revision history limit is 1 or more")
	}
	if d.Strategy != nil && d.StrategySettings == nil {
		return invalid(op, "a new strategy needs strategySettings")
	}
	return CheckStrategySettingsSize(op, d.StrategySettings)
}

// UpdateItem is one preset of a partial bulk update.
type UpdateItem struct {
	ID    entity.DeploymentPresetID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.DeploymentPresetID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxNameLength {
		return invalid(op, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxNameLength))
	}
	return nil
}

func checkClusterMode(op errcode.Operation, m ClusterMode) error {
	if m != ClusterSingleNode && m != ClusterMultiNode {
		return invalid(op, fmt.Sprintf("%q is not a cluster mode", string(m)))
	}
	return nil
}

// checkEnviron checks that raw, when given, is a JSON object of text values whose names a
// kernel takes.
func checkEnviron(op errcode.Operation, raw json.RawMessage) error {
	if err := checkTextObject(op, "environ", raw); err != nil {
		return err
	}
	if why := resourceopts.EnvironRefusal(raw); why != "" {
		return invalid(op, why)
	}
	return nil
}

// checkTextObject checks that raw, when given, is a JSON object whose values are text.
func checkTextObject(op errcode.Operation, field string, raw json.RawMessage) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	var obj map[string]string
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return invalid(op, field+" is a JSON object of text values")
	}
	return nil
}

func checkSlots(op errcode.Operation, slots []Slot) error {
	for i, s := range slots {
		if n := utf8.RuneCountInString(s.Name); n < 1 || n > 64 {
			return invalid(op, "a slot name has 1 to 64 characters")
		}
		if slices.ContainsFunc(slots[:i], func(o Slot) bool { return o.Name == s.Name }) {
			return invalid(op, fmt.Sprintf("slot %q is named twice", s.Name))
		}
		if err := CheckQuantity(op, s.Name, s.Quantity, false); err != nil {
			return err
		}
	}
	return nil
}

// CheckQuantity checks the quantity of a slot: a decimal that fits numeric(24,6) and is
// positive, or zero or more where allowZero.
func CheckQuantity(op errcode.Operation, slot, quantity string, allowZero bool) error {
	if !query.Decimal(quantity).Valid() || strings.HasPrefix(quantity, "-") {
		return invalid(op, "the quantity of "+slot+" is a decimal of 0 or more")
	}
	whole, fraction, _ := strings.Cut(quantity, ".")
	if len(strings.TrimLeft(whole, "0")) > maxQuantityDigits || len(fraction) > maxQuantityFraction {
		return invalid(op, fmt.Sprintf("the quantity of %s has at most %d digits before and %d after the point", slot, maxQuantityDigits, maxQuantityFraction))
	}
	if !allowZero && strings.Trim(quantity, "0.") == "" {
		return invalid(op, "the quantity of "+slot+" is over 0")
	}
	return nil
}

// checkIngressFrontends checks the number of the frontends, their target ports and that each
// port and ingress gateway group is named once.
func checkIngressFrontends(op errcode.Operation, list []IngressFrontend) error {
	if len(list) > MaxIngressFrontends {
		return invalid(op, fmt.Sprintf("ingressFrontends takes at most %d frontends", MaxIngressFrontends))
	}
	type target struct {
		port  int32
		group ingressgatewaygroupentity.IngressGatewayGroupID
	}
	seen := make(map[target]bool, len(list))
	for i, f := range list {
		t := target{group: f.GroupID}
		if p := f.TargetPort; p != nil {
			if *p < 1 || *p > math.MaxUint16 {
				return invalidFrontend(op, i, ".target_port", fmt.Sprintf("targetPort is 1 to %d", math.MaxUint16))
			}
			t.port = *p
		}
		if seen[t] {
			return invalidFrontend(op, i, "", "a port and an ingress gateway group are named more than once")
		}
		seen[t] = true
	}
	return nil
}

// invalidFrontend refuses the item at index of the ingress frontends, naming its field.
func invalidFrontend(op errcode.Operation, index int, field, msg string) error {
	path := fmt.Sprintf("deployment_defaults.ingress_frontends[%d]%s", index, field)
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg).
		Wrap(entityext.FieldErrors{{Path: path, Rule: "invalid", Msg: msg}})
}

func checkValues(op errcode.Operation, values []Value) error {
	for i, v := range values {
		if slices.ContainsFunc(values[:i], func(o Value) bool { return o.RuntimeVariantPresetID == v.RuntimeVariantPresetID }) {
			return invalid(op, fmt.Sprintf("runtime variant preset %s is named twice", v.RuntimeVariantPresetID))
		}
	}
	return nil
}

// CheckValue checks that value matches the value type of a runtime variant preset: `str`,
// `int`, `float`, `bool` or `flag`. A flag takes `true` or `false`, as a bool does.
func CheckValue(op errcode.Operation, id entity.RuntimeVariantPresetID, valueType, value string) error {
	bad := func() error {
		return invalid(op, fmt.Sprintf("the value of runtime variant preset %s is not a %s", id, valueType))
	}
	switch valueType {
	case "int":
		if _, err := strconv.ParseInt(value, 10, 64); err != nil {
			return bad()
		}
	case "float":
		if _, err := strconv.ParseFloat(value, 64); err != nil {
			return bad()
		}
	case "bool", "flag":
		if value != "true" && value != "false" {
			return bad()
		}
	}
	return nil
}

// modelDefinitionKeys are the keys a model definition holds, by the object that holds them.
func modelDefinitionKeys(object string) []string {
	switch object {
	case "model":
		return []string{"name", "model_path", "service", "metadata"}
	case "service":
		return []string{"pre_start_actions", "start_command", "shell", "port", "health_check"}
	case "health_check":
		return []string{"enable", "interval", "path", "max_retries", "max_wait_time", "expected_status_code", "initial_delay"}
	case "metadata":
		return []string{"author", "title", "version", "created", "last_modified", "description", "task", "category", "architecture", "framework", "label", "license", "min_resource"}
	}
	return nil
}

// checkModelDefinition checks a model definition that is given: an object with a `models` list
// whose items name a `service`, and only the keys of the definition.
func checkModelDefinition(op errcode.Operation, raw json.RawMessage) error {
	if len(bytes.TrimSpace(raw)) == 0 || isNull(raw) {
		return nil
	}
	var def struct {
		Models []map[string]json.RawMessage `json:"models"`
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil || top == nil {
		return invalid(op, "modelDefinition is a JSON object")
	}
	if len(top) != 1 {
		return invalid(op, "modelDefinition holds models only")
	}
	if err := json.Unmarshal(raw, &def); err != nil || def.Models == nil {
		return invalid(op, "modelDefinition holds a list of models")
	}
	for _, m := range def.Models {
		if err := checkDefinitionObject(op, "model", m); err != nil {
			return err
		}
		svc, ok := m["service"]
		if !ok || isNull(svc) {
			return invalid(op, "every model of modelDefinition needs a service")
		}
		if err := checkService(op, svc); err != nil {
			return err
		}
		if md, ok := m["metadata"]; ok && !isNull(md) {
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(md, &obj); err != nil || obj == nil {
				return invalid(op, "metadata is a JSON object")
			}
			if err := checkDefinitionObject(op, "metadata", obj); err != nil {
				return err
			}
		}
	}
	return nil
}

func checkService(op errcode.Operation, raw json.RawMessage) error {
	var svc map[string]json.RawMessage
	if err := json.Unmarshal(raw, &svc); err != nil || svc == nil {
		return invalid(op, "service is a JSON object")
	}
	if err := checkDefinitionObject(op, "service", svc); err != nil {
		return err
	}
	if p, ok := svc["port"]; ok && !isNull(p) {
		var port int64
		if json.Unmarshal(p, &port) != nil || port < 1 || port > math.MaxUint16 {
			return invalid(op, "port is an integer from 1 to 65535")
		}
	}
	if hc, ok := svc["health_check"]; ok && !isNull(hc) {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(hc, &obj); err != nil || obj == nil {
			return invalid(op, "health_check is a JSON object")
		}
		return checkDefinitionObject(op, "health_check", obj)
	}
	return nil
}

func checkDefinitionObject(op errcode.Operation, object string, obj map[string]json.RawMessage) error {
	keys := modelDefinitionKeys(object)
	for k := range obj {
		if !slices.Contains(keys, k) {
			return invalid(op, fmt.Sprintf("%q is not a key of %s in modelDefinition", k, object))
		}
	}
	return nil
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), []byte("null")) }

// CheckStrategySettingsSize checks the size of the strategy settings. The strategy and its
// settings are checked by the store with deployment.CheckStrategy.
func CheckStrategySettingsSize(op errcode.Operation, settings json.RawMessage) error {
	if len(settings) > MaxStrategySettingsBytes {
		return invalid(op, "strategySettings is over the size limit")
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each preset once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.DeploymentPresetID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no deployment revision preset is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d deployment revision presets are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.DeploymentPresetID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("deployment revision preset %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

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
