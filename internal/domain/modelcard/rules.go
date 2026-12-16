package modelcard

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/query"
)

// The sizes of the text columns of `model_cards` in characters.
const (
	MaxNameLength      = 512
	MaxAuthorLength    = 256
	MaxTitleLength     = 512
	MaxVersionLength   = 64
	MaxCategoryLength  = 128
	MaxSlotNameLength  = 64
	maxQuantityDigits  = 18
	maxQuantityFracLen = 6
)

// MaxBulkItems is the number of items a partial bulk operation takes at most.
const MaxBulkItems = 100

// CreateInput is the input of a create.
type CreateInput struct {
	ProjectID    entity.ProjectID
	Name         string
	VFolderID    entity.VFolderID
	Author       *string
	Title        *string
	ModelVersion *string
	Description  *string
	Task         *string
	Category     *string
	Architecture *string
	License      *string
	Framework    []string
	Label        []string
	Readme       *string
	// AccessLevel is nil for the default, internal.
	AccessLevel  *AccessLevel
	Requirements []Requirement
}

// Validate checks the input.
func (in CreateInput) Validate() error {
	op := errcode.Create
	if err := checkLength(op, span{"name", 1, MaxNameLength}, in.Name); err != nil {
		return err
	}
	for _, f := range []struct {
		name string
		v    *string
		max  int
	}{
		{"author", in.Author, MaxAuthorLength}, {"title", in.Title, MaxTitleLength},
		{"modelVersion", in.ModelVersion, MaxVersionLength}, {"task", in.Task, MaxCategoryLength},
		{"category", in.Category, MaxCategoryLength}, {"architecture", in.Architecture, MaxCategoryLength},
		{"license", in.License, MaxCategoryLength},
	} {
		if f.v != nil {
			if err := checkLength(op, span{f.name, 0, f.max}, *f.v); err != nil {
				return err
			}
		}
	}
	if in.AccessLevel != nil {
		if err := checkAccessLevel(op, *in.AccessLevel); err != nil {
			return err
		}
	}
	return checkRequirements(op, in.Requirements)
}

// UpdateInput is the input of an update. A field left out stays, and a text field set to null
// is cleared. The project is not changed. The requirements that are given replace the stored
// ones as a whole; an empty slice clears them.
type UpdateInput struct {
	Name         *string
	VFolderID    *entity.VFolderID
	Author       patch.Value[string]
	Title        patch.Value[string]
	ModelVersion patch.Value[string]
	Description  patch.Value[string]
	Task         patch.Value[string]
	Category     patch.Value[string]
	Architecture patch.Value[string]
	License      patch.Value[string]
	Framework    []string
	Label        []string
	Readme       patch.Value[string]
	AccessLevel  *AccessLevel
	Requirements []Requirement
}

// IsEmpty reports whether the input changes nothing.
func (in UpdateInput) IsEmpty() bool {
	return in.Name == nil && in.VFolderID == nil && in.Author.IsOmitted() && in.Title.IsOmitted() &&
		in.ModelVersion.IsOmitted() && in.Description.IsOmitted() && in.Task.IsOmitted() &&
		in.Category.IsOmitted() && in.Architecture.IsOmitted() && in.License.IsOmitted() &&
		in.Framework == nil && in.Label == nil && in.Readme.IsOmitted() && in.AccessLevel == nil &&
		in.Requirements == nil
}

// Validate checks the input.
func (in UpdateInput) Validate() error {
	op := errcode.Update
	if in.Name != nil {
		if err := checkLength(op, span{"name", 1, MaxNameLength}, *in.Name); err != nil {
			return err
		}
	}
	for _, f := range []struct {
		name string
		v    patch.Value[string]
		max  int
	}{
		{"author", in.Author, MaxAuthorLength}, {"title", in.Title, MaxTitleLength},
		{"modelVersion", in.ModelVersion, MaxVersionLength}, {"task", in.Task, MaxCategoryLength},
		{"category", in.Category, MaxCategoryLength}, {"architecture", in.Architecture, MaxCategoryLength},
		{"license", in.License, MaxCategoryLength},
	} {
		if v, ok := f.v.Get(); ok {
			if err := checkLength(op, span{f.name, 0, f.max}, v); err != nil {
				return err
			}
		}
	}
	if in.AccessLevel != nil {
		if err := checkAccessLevel(op, *in.AccessLevel); err != nil {
			return err
		}
	}
	return checkRequirements(op, in.Requirements)
}

// UpdateItem is one model card of a partial bulk update.
type UpdateItem struct {
	ID    entity.ModelCardID
	Input UpdateInput
}

// ItemID returns ID.
func (it UpdateItem) ItemID() entity.ModelCardID { return it.ID }

// ItemInput returns Input.
func (it UpdateItem) ItemInput() UpdateInput { return it.Input }

func invalid(op errcode.Operation, msg string) error {
	return errcode.NewEntity(Type(), op, errcode.InvalidInput).WithMsg(msg)
}

// span is the allowed number of characters of a text field.
type span struct {
	field  string
	lo, hi int
}

func checkLength(op errcode.Operation, s span, v string) error {
	if n := utf8.RuneCountInString(v); n < s.lo || n > s.hi {
		return invalid(op, fmt.Sprintf("%s has %d characters, not %d to %d", s.field, n, s.lo, s.hi))
	}
	return nil
}

func checkAccessLevel(op errcode.Operation, l AccessLevel) error {
	if l != AccessPublic && l != AccessInternal {
		return invalid(op, fmt.Sprintf("%q is not an access level", string(l)))
	}
	return nil
}

func checkRequirements(op errcode.Operation, rs []Requirement) error {
	for i, r := range rs {
		if err := checkLength(op, span{"a slot name", 1, MaxSlotNameLength}, r.SlotName); err != nil {
			return err
		}
		if slices.ContainsFunc(rs[:i], func(o Requirement) bool { return o.SlotName == r.SlotName }) {
			return invalid(op, fmt.Sprintf("slot %q is named twice", r.SlotName))
		}
		if !query.Decimal(r.MinQuantity).Valid() || strings.HasPrefix(r.MinQuantity, "-") {
			return invalid(op, "the least quantity of "+r.SlotName+" is a decimal of 0 or more")
		}
		whole, fraction, _ := strings.Cut(r.MinQuantity, ".")
		if len(strings.TrimLeft(whole, "0")) > maxQuantityDigits || len(fraction) > maxQuantityFracLen {
			return invalid(op, fmt.Sprintf("the least quantity of %s has at most %d digits before and %d after the point", r.SlotName, maxQuantityDigits, maxQuantityFracLen))
		}
	}
	return nil
}

// ValidateBulkIDs checks the ids of a partial bulk operation: at least one, at most
// MaxBulkItems, and each model card once.
func ValidateBulkIDs(op errcode.Operation, ids []entity.ModelCardID) error {
	switch {
	case len(ids) == 0:
		return invalid(op, "no model card is named")
	case len(ids) > MaxBulkItems:
		return invalid(op, fmt.Sprintf("%d model cards are named, over the limit %d", len(ids), MaxBulkItems))
	}
	seen := make(map[entity.ModelCardID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			return invalid(op, fmt.Sprintf("model card %s is named twice", id))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// NotAModelStore is the error of a create into a project that is not a model store.
func NotAModelStore() error {
	return invalid(errcode.Create, "the project is not a model-store project")
}

// NotAModelFolder is the error of a virtual folder that is not a model folder of the project.
func NotAModelFolder(op errcode.Operation) error {
	return invalid(op, "the virtual folder is not a model folder of the project")
}

// NotSupported is the error of a request the API does not answer.
func NotSupported(op errcode.Operation, what string) error {
	return errcode.NewEntity(Type(), op, errcode.NotImplemented).WithMsg(what + " is not supported")
}
