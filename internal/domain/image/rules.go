package image

import (
	"fmt"
	"math/big"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/lifecycle"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The limits of the input.
const (
	MaxBulkItems        = 100
	MaxLabelOverrides   = 128
	MaxResourceLimits   = 32
	MaxLabelKeyLength   = 256
	MaxLabelValueLength = 4096
	MaxSlotNameLength   = 64
	MaxAliasLength      = 256

	// maxDecimalDigits and maxDecimalScale are the size of numeric(24,6).
	maxDecimalDigits = 18
	maxDecimalScale  = 6
)

// UpdateInput is the input of an update. A field left out or set to null stays as it is. A
// list replaces the stored one as a whole.
type UpdateInput struct {
	Type           patch.Value[Type]
	LabelOverrides patch.Value[[]LabelOverride]
	ResourceLimits patch.Value[[]ResourceLimit]
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return !in.Type.IsSet() && !in.LabelOverrides.IsSet() && !in.ResourceLimits.IsSet()
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	if t, ok := in.Type.Get(); ok {
		switch t {
		case TypeCompute, TypeSystem, TypeService:
		default:
			return invalid(errcode.Update, fmt.Sprintf("unknown image type %q", t))
		}
	}
	if list, ok := in.LabelOverrides.Get(); ok {
		if err := checkLabelOverrides(list); err != nil {
			return err
		}
	}
	if list, ok := in.ResourceLimits.Get(); ok {
		return checkResourceLimits(list)
	}
	return nil
}

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(EntityType(), op, errcode.InvalidInput).WithMsg(msg)
}

func checkLabelOverrides(list []LabelOverride) error {
	if len(list) > MaxLabelOverrides {
		return invalid(errcode.Update, fmt.Sprintf("%d label overrides are given, over the limit %d", len(list), MaxLabelOverrides))
	}
	seen := make(map[string]struct{}, len(list))
	for _, o := range list {
		if n := utf8.RuneCountInString(o.Key); n < 1 || n > MaxLabelKeyLength {
			return invalid(errcode.Update, fmt.Sprintf("a label key has %d characters, outside 1 to %d", n, MaxLabelKeyLength))
		}
		if _, ok := seen[o.Key]; ok {
			return invalid(errcode.Update, fmt.Sprintf("the label %q is given twice", o.Key))
		}
		seen[o.Key] = struct{}{}
		if o.Value == nil {
			continue
		}
		if n := utf8.RuneCountInString(*o.Value); n > MaxLabelValueLength {
			return invalid(errcode.Update, fmt.Sprintf("the value of the label %q has %d characters, over the limit %d", o.Key, n, MaxLabelValueLength))
		}
		if o.Key == LabelServicePorts {
			if err := CheckServicePorts(*o.Value); err != nil {
				return invalid(errcode.Update, err.Error())
			}
		}
	}
	return nil
}

func checkResourceLimits(list []ResourceLimit) error {
	if len(list) > MaxResourceLimits {
		return invalid(errcode.Update, fmt.Sprintf("%d resource limits are given, over the limit %d", len(list), MaxResourceLimits))
	}
	seen := make(map[string]struct{}, len(list))
	for _, l := range list {
		if n := utf8.RuneCountInString(l.SlotName); n < 1 || n > MaxSlotNameLength {
			return invalid(errcode.Update, fmt.Sprintf("a slot name has %d characters, outside 1 to %d", n, MaxSlotNameLength))
		}
		if _, ok := seen[l.SlotName]; ok {
			return invalid(errcode.Update, fmt.Sprintf("the resource slot %q is given twice", l.SlotName))
		}
		seen[l.SlotName] = struct{}{}
		if l.Min == nil && l.Max == nil {
			return invalid(errcode.Update, fmt.Sprintf("the limit of %q needs a min or a max", l.SlotName))
		}
		lo, err := parseBound(l.SlotName, "min", l.Min)
		if err != nil {
			return err
		}
		hi, err := parseBound(l.SlotName, "max", l.Max)
		if err != nil {
			return err
		}
		if lo != nil && hi != nil && lo.Cmp(hi) > 0 {
			return invalid(errcode.Update, fmt.Sprintf("the min of %q is above its max", l.SlotName))
		}
	}
	return nil
}

func parseBound(slot, which string, s *string) (*big.Rat, error) {
	if s == nil {
		return nil, nil
	}
	r, ok := parseDecimal(*s)
	if !ok {
		return nil, invalid(errcode.Update, fmt.Sprintf("the %s of %q is not a non-negative decimal number of at most %d digits and %d decimals", which, slot, maxDecimalDigits, maxDecimalScale))
	}
	return r, nil
}

// parseDecimal reads a non-negative decimal number with at most 18 digits before the point and
// 6 after, the size of numeric(24,6).
func parseDecimal(s string) (*big.Rat, bool) {
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || len(whole) > maxDecimalDigits || len(frac) > maxDecimalScale {
		return nil, false
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return nil, false
			}
		}
	}
	if strings.Contains(s, ".") && frac == "" {
		return nil, false
	}
	return new(big.Rat).SetString(s)
}

// UpdateItem is one image of a partial bulk update.
type UpdateItem struct {
	ID    entity.ImageID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ImageID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

// Conflicts are the conflicts a request on a purged image answers.
func Conflicts() lifecycle.Conflicts { return lifecycle.New(EntityType()) }

// CheckUpdatable returns a conflict for an image whose purge is requested or under way, which
// no update changes.
func CheckUpdatable(state lifecycle.State, desired lifecycle.DesiredState) error {
	if desired == lifecycle.DesiredPurged || state == lifecycle.StatePurging {
		return Conflicts().Update()
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each image once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ImageID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no image is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d images are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ImageID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("image %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// AddAliasInput is the input of an alias add.
type AddAliasInput struct {
	ImageID entity.ImageID
	Alias   string
}

// Validate checks the input.
func (in AddAliasInput) Validate() error {
	if n := utf8.RuneCountInString(in.Alias); n < 1 || n > MaxAliasLength {
		return errcode.NewField(EntityType(), "alias", errcode.Create, errcode.InvalidInput).
			WithMsg(fmt.Sprintf("an alias has %d characters, outside 1 to %d", n, MaxAliasLength))
	}
	return nil
}

// AliasConflict is the conflict of an alias another image has.
func AliasConflict() error {
	return errcode.NewField(EntityType(), "alias", errcode.Create, errcode.Conflict).WithMsg("the alias is used already")
}

// NamespaceNotReady is the conflict of a restore of an image whose container registry
// namespace is not ready.
func NamespaceNotReady() error {
	return errcode.NewEntity(EntityType(), errcode.Restore, errcode.Conflict).
		WithMsg("the container registry namespace of the image is not ready")
}

// NamespaceNotFound is the not found of a search within a container registry namespace that
// does not exist.
func NamespaceNotFound() error {
	return errcode.NewEntity(EntityType(), errcode.Search, errcode.NotFound).
		WithMsg("a container registry namespace of the search does not exist")
}

// ProjectNotFound is the not found of a search of the images of a project that does not
// exist.
func ProjectNotFound() error {
	return errcode.NewEntity(EntityType(), errcode.Search, errcode.NotFound).
		WithMsg("the project of the search does not exist")
}

// UnknownResourceSlot is the error of a resource limit that names a slot no resource slot
// type has.
func UnknownResourceSlot() error {
	return invalid(errcode.Update, "a resource limit names a resource slot that does not exist")
}

// UsedByPreset is the conflict of a purge request on an image a deployment revision preset
// refers to.
func UsedByPreset() error {
	return errcode.NewEntity(EntityType(), errcode.Purge, errcode.Conflict).
		WithMsg("a deployment revision preset refers to the image")
}
