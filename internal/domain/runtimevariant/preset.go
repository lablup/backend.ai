package runtimevariant

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The limits of the columns of `runtime_variant_presets`.
const (
	MaxPresetNameLength   = 256
	MaxKeyLength          = 256
	MaxCategoryLength     = 64
	MaxDisplayNameLength  = 256
	MaxDefaultValueLength = 512
)

// bitSize is the size of the integer and the float a default value is read as.
const bitSize = 64

// RankStep is the gap between the ranks of the presets a create makes.
const RankStep = 100

// PresetTarget is where the value of a preset goes.
type PresetTarget string

// The preset targets, as the column holds them.
const (
	// TargetEnv is an environment variable.
	TargetEnv PresetTarget = "env"
	// TargetArgs is a command line argument.
	TargetArgs PresetTarget = "args"
)

// Valid reports whether t is a preset target.
func (t PresetTarget) Valid() bool { return t == TargetEnv || t == TargetArgs }

// PresetValueType is the type of the value of a preset.
type PresetValueType string

// The value types, as the column holds them.
const (
	ValueStr   PresetValueType = "str"
	ValueInt   PresetValueType = "int"
	ValueFloat PresetValueType = "float"
	ValueBool  PresetValueType = "bool"
	// ValueFlag is an argument with no value; it is for TargetArgs only.
	ValueFlag PresetValueType = "flag"
)

// Valid reports whether t is a value type.
func (t PresetValueType) Valid() bool {
	switch t {
	case ValueStr, ValueInt, ValueFloat, ValueBool, ValueFlag:
		return true
	}
	return false
}

// Preset is a runtime variant preset as the layers exchange it. UIOption is a JSON object, or
// nil when the column is NULL.
type Preset struct {
	ID                entity.RuntimeVariantPresetID
	RuntimeVariantID  entity.RuntimeVariantID
	Name              string
	Description       *string
	Rank              int32
	Target            PresetTarget
	ValueType         PresetValueType
	DefaultValue      *string
	Key               string
	Required          bool
	AddedVersion      *string
	DeprecatedVersion *string
	Category          *string
	DisplayName       *string
	UIOption          []byte
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// PresetType is the entity type of a runtime variant preset.
func PresetType() entity.Type { return entity.RuntimeVariantPresetKind{}.Type() }

// PresetCreateInput is the input of a create. The rank is not an input: the store makes it the
// largest rank of the runtime variant plus 100.
type PresetCreateInput struct {
	RuntimeVariantID  entity.RuntimeVariantID
	Name              string
	Description       *string
	Category          *string
	DisplayName       *string
	Target            PresetTarget
	ValueType         PresetValueType
	DefaultValue      *string
	Key               string
	Required          bool
	AddedVersion      *string
	DeprecatedVersion *string
	UIOption          json.RawMessage
}

// Validate checks the input.
func (in PresetCreateInput) Validate() error {
	const op = errcode.Create
	if err := checkPresetName(op, in.Name); err != nil {
		return err
	}
	if err := checkKey(op, in.Key); err != nil {
		return err
	}
	if err := checkOptionalLengths(op, in.Category, in.DisplayName, in.DefaultValue); err != nil {
		return err
	}
	if !in.Target.Valid() {
		return presetInvalid(op, fmt.Sprintf("%q is not a preset target", string(in.Target)))
	}
	if !in.ValueType.Valid() {
		return presetInvalid(op, fmt.Sprintf("%q is not a value type", string(in.ValueType)))
	}
	if err := CheckCombination(op, in.Target, in.ValueType, in.DefaultValue); err != nil {
		return err
	}
	if err := checkVersions(op, in.AddedVersion, in.DeprecatedVersion); err != nil {
		return err
	}
	if in.UIOption != nil {
		return CheckUIOption(op, in.UIOption)
	}
	return nil
}

// PresetUpdateInput is the input of an update. A field left out stays. A description, a
// category, a display name, a default value, the versions and the UI option sent as null are
// cleared; the other fields are not cleared.
type PresetUpdateInput struct {
	Name              patch.Value[string]
	Rank              patch.Value[int]
	Description       patch.Value[string]
	Category          patch.Value[string]
	DisplayName       patch.Value[string]
	Target            patch.Value[PresetTarget]
	ValueType         patch.Value[PresetValueType]
	DefaultValue      patch.Value[string]
	Key               patch.Value[string]
	Required          patch.Value[bool]
	AddedVersion      patch.Value[string]
	DeprecatedVersion patch.Value[string]
	UIOption          patch.Value[json.RawMessage]
}

// IsEmpty reports whether the input changes nothing.
func (in PresetUpdateInput) IsEmpty() bool {
	return in.Name.IsOmitted() && in.Rank.IsOmitted() && in.Description.IsOmitted() && in.Category.IsOmitted() &&
		in.DisplayName.IsOmitted() && in.Target.IsOmitted() && in.ValueType.IsOmitted() &&
		in.DefaultValue.IsOmitted() && in.Key.IsOmitted() && in.Required.IsOmitted() &&
		in.AddedVersion.IsOmitted() && in.DeprecatedVersion.IsOmitted() && in.UIOption.IsOmitted()
}

// Validate checks the input: the fields that cannot be cleared are not null, and a value that
// is set passes the check of a create. The rule that joins fields (the value type with the
// target and the default value) is checked on the row the update ends with: see
// CheckCombination.
func (in PresetUpdateInput) Validate() error {
	const op = errcode.Update
	for _, f := range []struct {
		name string
		null bool
	}{
		{"name", in.Name.IsNull()}, {"rank", in.Rank.IsNull()}, {"presetTarget", in.Target.IsNull()},
		{"valueType", in.ValueType.IsNull()}, {"key", in.Key.IsNull()}, {"required", in.Required.IsNull()},
	} {
		if f.null {
			return presetInvalid(op, f.name+" cannot be null")
		}
	}
	if v, ok := in.Name.Get(); ok {
		if err := checkPresetName(op, v); err != nil {
			return err
		}
	}
	if v, ok := in.Key.Get(); ok {
		if err := checkKey(op, v); err != nil {
			return err
		}
	}
	if v, ok := in.Rank.Get(); ok {
		if v < 0 || v > math.MaxInt32 {
			return presetInvalid(op, fmt.Sprintf("rank %d is outside 0 to %d", v, math.MaxInt32))
		}
	}
	if err := checkOptionalLengths(op, setValue(in.Category), setValue(in.DisplayName), setValue(in.DefaultValue)); err != nil {
		return err
	}
	if v, ok := in.Target.Get(); ok && !v.Valid() {
		return presetInvalid(op, fmt.Sprintf("%q is not a preset target", string(v)))
	}
	if v, ok := in.ValueType.Get(); ok && !v.Valid() {
		return presetInvalid(op, fmt.Sprintf("%q is not a value type", string(v)))
	}
	if err := checkVersions(op, setValue(in.AddedVersion), setValue(in.DeprecatedVersion)); err != nil {
		return err
	}
	if v, ok := in.UIOption.Get(); ok {
		return CheckUIOption(op, v)
	}
	return nil
}

// setValue is the value of v when it is set, and nil for a field left out or sent as null.
func setValue(v patch.Value[string]) *string {
	s, ok := v.Get()
	if !ok {
		return nil
	}
	return &s
}

// PresetUpdateItem is one runtime variant preset of an update.
type PresetUpdateItem struct {
	ID    entity.RuntimeVariantPresetID
	Input PresetUpdateInput
}

// ItemID returns ID.
func (it PresetUpdateItem) ItemID() entity.RuntimeVariantPresetID { return it.ID }

// ItemInput returns Input.
func (it PresetUpdateItem) ItemInput() PresetUpdateInput { return it.Input }

func presetInvalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(PresetType(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkPresetName(op errcode.Operation, name string) error {
	if n := utf8.RuneCountInString(name); n < 1 || n > MaxPresetNameLength {
		return presetInvalid(op, fmt.Sprintf("name has %d characters, not 1 to %d", n, MaxPresetNameLength))
	}
	return nil
}

func checkKey(op errcode.Operation, key string) error {
	if n := utf8.RuneCountInString(key); n < 1 || n > MaxKeyLength {
		return presetInvalid(op, fmt.Sprintf("key has %d characters, not 1 to %d", n, MaxKeyLength))
	}
	return nil
}

func checkOptionalLengths(op errcode.Operation, category, displayName, defaultValue *string) error {
	for _, f := range []struct {
		name  string
		value *string
		limit int
	}{
		{"category", category, MaxCategoryLength},
		{"displayName", displayName, MaxDisplayNameLength},
		{"defaultValue", defaultValue, MaxDefaultValueLength},
	} {
		if f.value == nil {
			continue
		}
		if n := utf8.RuneCountInString(*f.value); n > f.limit {
			return presetInvalid(op, fmt.Sprintf("%s has %d characters, over the limit %d", f.name, n, f.limit))
		}
	}
	return nil
}

func checkVersions(op errcode.Operation, added, deprecated *string) error {
	for _, f := range []struct {
		name  string
		value *string
	}{{"addedVersion", added}, {"deprecatedVersion", deprecated}} {
		if f.value == nil {
			continue
		}
		if _, ok := ParseVersion(*f.value); !ok {
			return presetInvalid(op, fmt.Sprintf("%s %q is not a version such as 1.2.3", f.name, *f.value))
		}
	}
	return nil
}

// CheckCombination checks the fields of a preset that depend on each other, on the values the
// preset has or ends up with: a flag is for the target args only, and a default value is a
// value of the value type.
func CheckCombination(op errcode.Operation, target PresetTarget, valueType PresetValueType, defaultValue *string) error {
	if valueType == ValueFlag && target != TargetArgs {
		return presetInvalid(op, "the value type flag is for the target args only")
	}
	if defaultValue == nil {
		return nil
	}
	if err := checkValue(valueType, *defaultValue); err != nil {
		return presetInvalid(op, fmt.Sprintf("defaultValue %q is not a valid %s: %s", *defaultValue, string(valueType), err))
	}
	return nil
}

// checkValue reads value as the type valueType. A bool and a flag are true, false, 1 or 0 in
// any letter case.
func checkValue(valueType PresetValueType, value string) error {
	switch valueType {
	case ValueStr:
		return nil
	case ValueInt:
		_, err := strconv.ParseInt(value, decimalBase, bitSize)
		return err
	case ValueFloat:
		_, err := strconv.ParseFloat(value, bitSize)
		return err
	case ValueBool, ValueFlag:
		switch strings.ToLower(value) {
		case "true", "false", "1", "0":
			return nil
		}
		return fmt.Errorf("expected one of true, false, 1, 0")
	}
	return fmt.Errorf("unknown value type")
}

// ValidatePresetBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each runtime variant preset once.
func ValidatePresetBulkIDs(op errcode.Operation, ids []entity.RuntimeVariantPresetID) error {
	switch {
	case len(ids) == 0:
		return presetInvalid(op, "no runtime variant preset is named")
	case len(ids) > MaxBulkItems:
		return presetInvalid(op, fmt.Sprintf("%d runtime variant presets are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.RuntimeVariantPresetID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return presetInvalid(op, fmt.Sprintf("runtime variant preset %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// PresetFilter is the filter of the search. The conditions that are set apply together, and
// And, Or and Not nest filters.
type PresetFilter struct {
	EntityID         *query.UUIDFilter
	RuntimeVariantID *query.UUIDFilter
	Name             *query.StringFilter
	Category         *query.StringFilter
	Key              *query.StringFilter
	Target           *query.EnumFilter[PresetTarget]
	ValueType        *query.EnumFilter[PresetValueType]
	Required         *bool
	// RuntimeVersion leaves the presets that version can use: from the added version up to,
	// not including, the deprecated version. A preset with no added version has no lower
	// limit and one with no deprecated version no upper limit.
	RuntimeVersion *string
	CreatedAt      *query.TimeFilter
	UpdatedAt      *query.TimeFilter

	// Labels is the condition on the labels of the preset.
	Labels *query.EntityLabelRelationFilter

	And []PresetFilter
	Or  []PresetFilter
	Not []PresetFilter
}

// IsEmpty reports whether the filter sets no condition.
func (f PresetFilter) IsEmpty() bool {
	return f.EntityID == nil && f.RuntimeVariantID == nil && f.Name == nil && f.Category == nil && f.Key == nil &&
		f.Target == nil && f.ValueType == nil && f.Required == nil && f.RuntimeVersion == nil &&
		f.CreatedAt == nil && f.UpdatedAt == nil && f.Labels == nil && f.And == nil && f.Or == nil && f.Not == nil
}

// PresetOrderField is a field the search sorts by.
type PresetOrderField int

// The order fields. The version fields sort the version text.
const (
	PresetOrderCreatedAt PresetOrderField = iota
	PresetOrderUpdatedAt
	PresetOrderName
	PresetOrderRank
	PresetOrderAddedVersion
	PresetOrderDeprecatedVersion
)

// PresetSearchInput is the input of the global and the public search.
type PresetSearchInput struct {
	Filter PresetFilter
	// Order is the list of order keys, the first key first. Nil is the default order,
	// created_at descending.
	Order []query.Order[PresetOrderField]
	Page  query.Page
	// Skip leaves out the parts of the answer the caller does not read. The zero value reads all.
	Skip query.Skip
}

// OffsetPage returns Page.
func (in PresetSearchInput) OffsetPage() query.Page { return in.Page }
