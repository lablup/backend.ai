package recipe

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/lablup/backend.ai/internal/domain/query"
	"github.com/lablup/backend.ai/internal/domain/resourceopts"
)

// maxNameLength is the length of the name of an input and of a run configuration, as
// sessiontemplate.MaxNameLength.
const maxNameLength = 128

// maxOptions is the number of choices of a select input at most.
const maxOptions = 100

// InputType is the form of the value of an input.
type InputType string

// The input types.
const (
	InputText    InputType = "text"
	InputNumber  InputType = "number"
	InputBoolean InputType = "boolean"
	InputSelect  InputType = "select"
	InputVFolder InputType = "vfolder"
)

// Target is where the value of an input goes: exactly one of the three.
type Target struct {
	// Environ is the name of an environment variable.
	Environ *string `json:"environ,omitzero"`
	// MountDestination is the path a folder is mounted at; for a vfolder input only.
	MountDestination *string `json:"mountDestination,omitzero"`
	// RuntimeVariantPresetID is a setting of the runtime variant of the common settings.
	RuntimeVariantPresetID *Reference `json:"runtimeVariantPresetId,omitzero"`
}

// Input is a value that differs from user to user.
type Input struct {
	Name     string    `json:"name"`
	Type     InputType `json:"type"`
	Required bool      `json:"required,omitzero"`
	// Options are the choices of a select input.
	Options []string `json:"options,omitzero"`
	// Default is the JSON value of a text, number, boolean or select input.
	Default jsontext.Value `json:"default,omitzero"`
	// DefaultVFolderID is the default of a vfolder input.
	DefaultVFolderID *Reference `json:"defaultVfolderId,omitzero"`
	Target           Target     `json:"target"`
}

func (c *checker) name(v string) {
	ok := strings.TrimSpace(v) != "" && utf8.RuneCountInString(v) <= maxNameLength
	c.require(ok, fmt.Sprintf("a name has 1 to %d characters", maxNameLength))
}

// inputs checks the inputs of a revision of common.
func (c *checker) inputs(inputs []Input, common Settings, public bool) {
	for i := range inputs {
		in := &inputs[i]
		c.path = "inputs." + in.Name + ": "
		c.name(in.Name)
		c.require(!slices.ContainsFunc(inputs[:i], func(o Input) bool { return o.Name == in.Name }),
			"the name is given twice")
		c.inputValue(in)
		c.require(!public || in.DefaultVFolderID == nil, "a public recipe has no default folder")
		c.target(in, common)
		c.require(!slices.ContainsFunc(inputs[:i], func(o Input) bool { return sameTarget(o.Target, in.Target) }),
			"another input has the same target")
	}
}

func (c *checker) inputValue(in *Input) {
	types := []InputType{InputText, InputNumber, InputBoolean, InputSelect, InputVFolder}
	c.require(slices.Contains(types, in.Type), fmt.Sprintf("%q is not an input type", string(in.Type)))
	if in.Type == InputSelect {
		c.require(len(in.Options) > 0 && len(in.Options) <= maxOptions,
			fmt.Sprintf("a select input has 1 to %d options", maxOptions))
		seen := make(map[string]struct{}, len(in.Options))
		for _, o := range in.Options {
			_, twice := seen[o]
			c.require(o != "" && !twice, "the options are different texts")
			seen[o] = struct{}{}
		}
	} else {
		c.require(in.Options == nil, "only a select input has options")
	}
	c.require(in.Type == InputVFolder || in.DefaultVFolderID == nil, "only a vfolder input has a default folder")
	if len(in.Default) == 0 || in.Default.Kind() == 'n' {
		in.Default = nil
		return
	}
	switch in.Type {
	case InputText, InputSelect:
		c.textDefault(in)
	case InputNumber:
		c.numberDefault(in)
	case InputBoolean:
		c.require(in.Default.Kind() == 't' || in.Default.Kind() == 'f', "the default is true or false")
	case InputVFolder:
		c.require(false, "a vfolder input names its default as a folder")
	}
}

func (c *checker) textDefault(in *Input) {
	var text string
	c.require(json.Unmarshal(in.Default, &text) == nil, "the default is a text")
	c.require(in.Type == InputText || slices.Contains(in.Options, text), "the default is one of the options")
	if quoted, err := jsontext.AppendQuote(nil, text); err == nil {
		in.Default = quoted
	}
}

// numberDefault writes a number without the zeros that do not change it, and never as a float.
func (c *checker) numberDefault(in *Input) {
	number := string(in.Default)
	c.require(query.Decimal(number).Valid(), "the default is a number without an exponent")
	in.Default = jsontext.Value(shortNumber(number))
}

// shortNumber is shortDecimal of a number that may be negative.
func shortNumber(number string) string {
	digits, negative := strings.CutPrefix(number, "-")
	if digits = shortDecimal(digits); negative && digits != "0" {
		return "-" + digits
	}
	return digits
}

func (c *checker) target(in *Input, common Settings) {
	t := in.Target
	given := 0
	for _, set := range []bool{t.Environ != nil, t.MountDestination != nil, t.RuntimeVariantPresetID != nil} {
		if set {
			given++
		}
	}
	c.require(given == 1, "the target is one of an environment variable, a mount and a runtime variant preset")
	c.require((in.Type == InputVFolder) == (t.MountDestination != nil), "a vfolder input, and no other, goes to a mount")
	switch {
	case t.Environ != nil:
		if _, session := common.(*SessionSettings); session {
			c.environKey(*t.Environ)
		} else {
			why := resourceopts.EnvironNameRefusal(*t.Environ)
			c.require(why == "", why)
		}
	case t.MountDestination != nil:
		c.require(*t.MountDestination != "", "the mount destination is empty")
		c.text("target.mountDestination", t.MountDestination, maxMountPath)
	case t.RuntimeVariantPresetID != nil:
		model, ok := common.(*ModelDeploymentSettings)
		c.require(ok && model.InitialRevision != nil && model.InitialRevision.RuntimeVariantID != nil,
			"a runtime variant preset needs a model deployment recipe with a runtime variant")
	}
}

// sameTarget reports whether two inputs write the same place. Deleted presets are not compared.
func sameTarget(a, b Target) bool {
	same := func(x, y *string) bool { return x != nil && y != nil && *x == *y }
	if x, y := a.RuntimeVariantPresetID, b.RuntimeVariantPresetID; x != nil && y != nil {
		_, known := x.ID()
		return known && *x == *y
	}
	return same(a.Environ, b.Environ) || same(a.MountDestination, b.MountDestination)
}

func inputPlaces(inputs []Input) []place {
	var out []place
	for i := range inputs {
		in := &inputs[i]
		out = append(out,
			place{kind: ReferenceVFolder, path: "inputs." + in.Name + ".defaultVfolderId", field: &in.DefaultVFolderID},
			place{
				kind:  ReferenceRuntimeVariantPreset,
				path:  "inputs." + in.Name + ".target.runtimeVariantPresetId",
				field: &in.Target.RuntimeVariantPresetID,
			})
	}
	return out
}

// SplitInputs returns a copy of the inputs without their references, the form that is stored,
// and the references taken out.
func SplitInputs(inputs []Input) ([]Input, []PlacedReference) {
	out := slices.Clone(inputs)
	return out, take(inputPlaces(out))
}

// JoinInputs returns a copy of the inputs with the references put back.
func JoinInputs(inputs []Input, refs []PlacedReference) ([]Input, error) {
	out := slices.Clone(inputs)
	if err := put(inputPlaces(out), refs); err != nil {
		return nil, err
	}
	return out, nil
}

// EqualInputs reports whether two checked lists say the same, whatever the order of the inputs
// and of their options.
func EqualInputs(a, b []Input) (bool, error) {
	x, err := comparedInputs(a)
	if err != nil {
		return false, err
	}
	y, err := comparedInputs(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(x, y), nil
}

func comparedInputs(inputs []Input) ([]byte, error) {
	sorted := slices.Clone(inputs)
	slices.SortFunc(sorted, func(x, y Input) int { return cmp.Compare(x.Name, y.Name) })
	for i := range sorted {
		// A deleted default folder is no default.
		if f := sorted[i].DefaultVFolderID; f != nil {
			if _, ok := f.ID(); !ok {
				sorted[i].DefaultVFolderID = nil
			}
		}
		sorted[i].Options = slices.Sorted(slices.Values(sorted[i].Options))
	}
	raw, err := json.Marshal(sorted, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("write recipe inputs: %w", err)
	}
	return raw, nil
}
