package runtimevariant_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
	"github.com/lablup/backend.ai/internal/domain/runtimevariant"
)

func TestVariantCreateInputName(t *testing.T) {
	cases := []struct {
		name  string
		input string
		ok    bool
	}{
		{"one character", "a", true},
		{"at the limit", strings.Repeat("あ", runtimevariant.MaxVariantNameLength), true},
		{"empty", "", false},
		{"over the limit", strings.Repeat("a", runtimevariant.MaxVariantNameLength+1), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := runtimevariant.VariantCreateInput{Name: c.input}.Validate()
			if c.ok != (err == nil) {
				t.Fatalf("Validate() = %v, want ok %v", err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("error %v is not InvalidInput", err)
			}
		})
	}
}

func TestVariantUpdateInput(t *testing.T) {
	if !(runtimevariant.VariantUpdateInput{}).IsEmpty() {
		t.Fatal("the zero input changes a field")
	}
	if (runtimevariant.VariantUpdateInput{Description: patch.Null[string]()}).IsEmpty() {
		t.Fatal("a null description changes nothing")
	}
	if err := (runtimevariant.VariantUpdateInput{Name: patch.Null[string]()}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("a null name = %v, want InvalidInput", err)
	}
	if err := (runtimevariant.VariantUpdateInput{Name: patch.Set("")}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Fatalf("an empty name = %v, want InvalidInput", err)
	}
	if err := (runtimevariant.VariantUpdateInput{Name: patch.Set("vllm")}).Validate(); err != nil {
		t.Fatalf("a name = %v", err)
	}
}

func TestValidateVariantBulkIDs(t *testing.T) {
	id := func() entity.RuntimeVariantID {
		return entity.NewID[entity.RuntimeVariantKind](uuid.Must(uuid.NewV7()))
	}
	dup := id()
	many := make([]entity.RuntimeVariantID, runtimevariant.MaxBulkItems+1)
	for i := range many {
		many[i] = id()
	}
	cases := []struct {
		name string
		ids  []entity.RuntimeVariantID
		ok   bool
	}{
		{"one", []entity.RuntimeVariantID{id()}, true},
		{"at the limit", many[:runtimevariant.MaxBulkItems], true},
		{"none", nil, false},
		{"over the limit", many, false},
		{"named twice", []entity.RuntimeVariantID{dup, dup}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := runtimevariant.ValidateVariantBulkIDs(errcode.Update, c.ids)
			if c.ok != (err == nil) {
				t.Fatalf("ValidateVariantBulkIDs() = %v, want ok %v", err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("error %v is not InvalidInput", err)
			}
		})
	}
}

func TestVariantOperationsAreOfTheVariant(t *testing.T) {
	if got := runtimevariant.VariantGetOperation().EntityType; got != runtimevariant.VariantType() {
		t.Fatalf("get entity type = %s, want %s", got, runtimevariant.VariantType())
	}
	if got := runtimevariant.PresetGetOperation().EntityType; got != runtimevariant.PresetType() {
		t.Fatalf("preset get entity type = %s, want %s", got, runtimevariant.PresetType())
	}
	if got := runtimevariant.PresetListByVariantOperation().EntityType; got != runtimevariant.VariantType() {
		t.Fatalf("list entity type = %s, want the runtime variant", got)
	}
}

func validPreset() runtimevariant.PresetCreateInput {
	return runtimevariant.PresetCreateInput{
		RuntimeVariantID: entity.NewID[entity.RuntimeVariantKind](uuid.Must(uuid.NewV7())),
		Name:             "dtype", Key: "--dtype",
		Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueStr,
	}
}

func ptr[T any](v T) *T { return &v }

func TestPresetCreateInput(t *testing.T) {
	cases := []struct {
		name string
		edit func(*runtimevariant.PresetCreateInput)
		ok   bool
	}{
		{"required fields", func(*runtimevariant.PresetCreateInput) {}, true},
		{"empty name", func(in *runtimevariant.PresetCreateInput) { in.Name = "" }, false},
		{"name over the limit", func(in *runtimevariant.PresetCreateInput) { in.Name = strings.Repeat("a", 257) }, false},
		{"empty key", func(in *runtimevariant.PresetCreateInput) { in.Key = "" }, false},
		{"category over the limit", func(in *runtimevariant.PresetCreateInput) { in.Category = ptr(strings.Repeat("a", 65)) }, false},
		{"display name over the limit", func(in *runtimevariant.PresetCreateInput) { in.DisplayName = ptr(strings.Repeat("a", 257)) }, false},
		{"default value over the limit", func(in *runtimevariant.PresetCreateInput) { in.DefaultValue = ptr(strings.Repeat("a", 513)) }, false},
		{"unknown target", func(in *runtimevariant.PresetCreateInput) { in.Target = "file" }, false},
		{"unknown value type", func(in *runtimevariant.PresetCreateInput) { in.ValueType = "list" }, false},
		{"flag with args", func(in *runtimevariant.PresetCreateInput) { in.ValueType = runtimevariant.ValueFlag }, true},
		{"flag with env", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.Target = runtimevariant.ValueFlag, runtimevariant.TargetEnv
		}, false},
		{"int default", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.DefaultValue = runtimevariant.ValueInt, ptr("42")
		}, true},
		{"int default that is not an int", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.DefaultValue = runtimevariant.ValueInt, ptr("4.2")
		}, false},
		{"float default", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.DefaultValue = runtimevariant.ValueFloat, ptr("0.95")
		}, true},
		{"float default that is not a float", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.DefaultValue = runtimevariant.ValueFloat, ptr("high")
		}, false},
		{"bool default in capitals", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.DefaultValue = runtimevariant.ValueBool, ptr("TRUE")
		}, true},
		{"bool default that is not a bool", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.DefaultValue = runtimevariant.ValueBool, ptr("yes")
		}, false},
		{"flag default that is not a bool", func(in *runtimevariant.PresetCreateInput) {
			in.ValueType, in.DefaultValue = runtimevariant.ValueFlag, ptr("on")
		}, false},
		{"str default", func(in *runtimevariant.PresetCreateInput) { in.DefaultValue = ptr("auto") }, true},
		{"versions", func(in *runtimevariant.PresetCreateInput) {
			in.AddedVersion, in.DeprecatedVersion = ptr("0.8.0"), ptr("1.0")
		}, true},
		{"version with a suffix", func(in *runtimevariant.PresetCreateInput) { in.AddedVersion = ptr("1.0.0rc1") }, false},
		{"version with four numbers", func(in *runtimevariant.PresetCreateInput) { in.DeprecatedVersion = ptr("1.2.3.4") }, false},
		{"version that is not a version", func(in *runtimevariant.PresetCreateInput) { in.AddedVersion = ptr("latest") }, false},
		{"ui option", func(in *runtimevariant.PresetCreateInput) { in.UIOption = json.RawMessage(`{"ui_type":"checkbox"}`) }, true},
		{"ui option of an unknown type", func(in *runtimevariant.PresetCreateInput) { in.UIOption = json.RawMessage(`{"ui_type":"dial"}`) }, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := validPreset()
			c.edit(&in)
			err := in.Validate()
			if c.ok != (err == nil) {
				t.Fatalf("Validate() = %v, want ok %v", err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("error %v is not InvalidInput", err)
			}
		})
	}
}

func TestPresetUpdateInput(t *testing.T) {
	if !(runtimevariant.PresetUpdateInput{}).IsEmpty() {
		t.Fatal("the zero input changes a field")
	}
	if (runtimevariant.PresetUpdateInput{UIOption: patch.Null[json.RawMessage]()}).IsEmpty() {
		t.Fatal("a null ui option changes nothing")
	}
	nulls := map[string]runtimevariant.PresetUpdateInput{
		"name":         {Name: patch.Null[string]()},
		"rank":         {Rank: patch.Null[int]()},
		"presetTarget": {Target: patch.Null[runtimevariant.PresetTarget]()},
		"valueType":    {ValueType: patch.Null[runtimevariant.PresetValueType]()},
		"key":          {Key: patch.Null[string]()},
		"required":     {Required: patch.Null[bool]()},
	}
	for name, in := range nulls {
		if err := in.Validate(); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("a null %s = %v, want InvalidInput", name, err)
		}
	}
	clears := runtimevariant.PresetUpdateInput{
		Description: patch.Null[string](), Category: patch.Null[string](), DisplayName: patch.Null[string](),
		DefaultValue: patch.Null[string](), AddedVersion: patch.Null[string](), DeprecatedVersion: patch.Null[string](),
		UIOption: patch.Null[json.RawMessage](),
	}
	if err := clears.Validate(); err != nil {
		t.Errorf("clearing the fields that allow it = %v", err)
	}
	if err := (runtimevariant.PresetUpdateInput{Rank: patch.Set(-1)}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a negative rank = %v, want InvalidInput", err)
	}
	if err := (runtimevariant.PresetUpdateInput{Target: patch.Set(runtimevariant.PresetTarget("file"))}).Validate(); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("an unknown target = %v, want InvalidInput", err)
	}
	if err := (runtimevariant.PresetUpdateInput{Key: patch.Set("--dtype"), Rank: patch.Set(300)}).Validate(); err != nil {
		t.Errorf("a key and a rank = %v", err)
	}
}

func TestCheckCombination(t *testing.T) {
	cases := []struct {
		name   string
		target runtimevariant.PresetTarget
		typ    runtimevariant.PresetValueType
		value  *string
		ok     bool
	}{
		{"flag on args", runtimevariant.TargetArgs, runtimevariant.ValueFlag, nil, true},
		{"flag on env", runtimevariant.TargetEnv, runtimevariant.ValueFlag, nil, false},
		{"int on env with an int", runtimevariant.TargetEnv, runtimevariant.ValueInt, ptr("7"), true},
		{"int with a word", runtimevariant.TargetEnv, runtimevariant.ValueInt, ptr("seven"), false},
		{"no default", runtimevariant.TargetEnv, runtimevariant.ValueInt, nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := runtimevariant.CheckCombination(errcode.Update, c.target, c.typ, c.value)
			if c.ok != (err == nil) {
				t.Fatalf("CheckCombination() = %v, want ok %v", err, c.ok)
			}
		})
	}
}

func TestParseVersion(t *testing.T) {
	cases := []struct {
		in   string
		want runtimevariant.Version
		ok   bool
	}{
		{"1", runtimevariant.Version{Major: 1}, true},
		{"0.9", runtimevariant.Version{Minor: 9}, true},
		{"0.9.1", runtimevariant.Version{Minor: 9, Patch: 1}, true},
		{"0.9.0rc1", runtimevariant.Version{Minor: 9}, true},
		{"12.34.56.78", runtimevariant.Version{Major: 12, Minor: 34, Patch: 56}, true},
		{"1.x", runtimevariant.Version{Major: 1}, true},
		{"999999999.0.0", runtimevariant.Version{Major: 999999999}, true},
		{"1234567890", runtimevariant.Version{}, false},
		{"", runtimevariant.Version{}, false},
		{"v1.0", runtimevariant.Version{}, false},
		{".1", runtimevariant.Version{}, false},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			got, ok := runtimevariant.ParseVersion(c.in)
			if ok != c.ok || (ok && got != c.want) {
				t.Fatalf("ParseVersion(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
			}
		})
	}
}

func TestCheckUIOption(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		ok   bool
	}{
		{"checkbox", `{"ui_type":"checkbox"}`, true},
		{"text input with no text", `{"ui_type":"text_input"}`, true},
		{"text input", `{"ui_type":"text_input","text":{"placeholder":"meta-llama"}}`, true},
		{"number input", `{"ui_type":"number_input","number":{"min":256,"max":131072}}`, true},
		{"slider", `{"ui_type":"slider","slider":{"min":0.1,"max":1.0,"step":0.05}}`, true},
		{"select", `{"ui_type":"select","choices":{"items":[{"value":"auto","label":"Auto"}]}}`, true},
		{"not an object", `[]`, false},
		{"null", `null`, false},
		{"no ui type", `{"text":{}}`, false},
		{"ui type is not a string", `{"ui_type":1}`, false},
		{"number input with a null number", `{"ui_type":"number_input","number":null}`, true},
		{"text input with a null text", `{"ui_type":"text_input","text":null}`, true},
		{"slider with a null slider", `{"ui_type":"slider","slider":null}`, false},
		{"unknown ui type", `{"ui_type":"dial"}`, false},
		{"slider with no slider", `{"ui_type":"slider"}`, false},
		{"slider with no max", `{"ui_type":"slider","slider":{"min":0}}`, false},
		{"slider with a string", `{"ui_type":"slider","slider":{"min":"0","max":1}}`, false},
		{"select with no choices", `{"ui_type":"select"}`, false},
		{"select with an item that has no label", `{"ui_type":"select","choices":{"items":[{"value":"auto"}]}}`, false},
		{"checkbox with a key of another type", `{"ui_type":"checkbox","text":{}}`, false},
		{"number input with the key of a slider", `{"ui_type":"number_input","slider":{"min":0,"max":1}}`, false},
		{"unknown key", `{"ui_type":"checkbox","color":"red"}`, false},
		{"unknown key in a section", `{"ui_type":"text_input","text":{"color":"red"}}`, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := runtimevariant.CheckUIOption(errcode.Create, []byte(c.raw))
			if c.ok != (err == nil) {
				t.Fatalf("CheckUIOption(%s) = %v, want ok %v", c.raw, err, c.ok)
			}
			if err != nil && !errors.Is(err, errcode.InvalidInput) {
				t.Fatalf("error %v is not InvalidInput", err)
			}
		})
	}
}

func TestValidatePresetBulkIDs(t *testing.T) {
	id := func() entity.RuntimeVariantPresetID {
		return entity.NewID[entity.RuntimeVariantPresetKind](uuid.Must(uuid.NewV7()))
	}
	dup := id()
	if err := runtimevariant.ValidatePresetBulkIDs(errcode.Purge, []entity.RuntimeVariantPresetID{id(), id()}); err != nil {
		t.Errorf("two ids = %v", err)
	}
	for name, ids := range map[string][]entity.RuntimeVariantPresetID{"none": nil, "named twice": {dup, dup}} {
		if err := runtimevariant.ValidatePresetBulkIDs(errcode.Purge, ids); !errors.Is(err, errcode.InvalidInput) {
			t.Errorf("%s = %v, want InvalidInput", name, err)
		}
	}
}

func TestValidVersion(t *testing.T) {
	for in, want := range map[string]bool{
		"1": true, "1.2": true, "1.2.3": true, "999999999.0.0": true, "0.10.0": true,
		"": false, "1.": false, ".1": false, "1.2.3.4": false, "1.0rc1": false, "v1": false, "1234567890": false, "1.2.3 ": false,
	} {
		if got := runtimevariant.ValidVersion(in); got != want {
			t.Errorf("ValidVersion(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestPresetUpdateMerge(t *testing.T) {
	cur := runtimevariant.Preset{
		Name: "dtype", Rank: 100, Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueInt,
		DefaultValue: ptr("4"), Key: "--dtype", Description: ptr("d"), Category: ptr("perf"), UIOption: []byte(`{"ui_type":"checkbox"}`),
	}
	got := runtimevariant.PresetUpdateInput{
		Name: patch.Set("dtype2"), Rank: patch.Set(300), Description: patch.Null[string](),
		UIOption: patch.Null[json.RawMessage](), DefaultValue: patch.Set("8"), Required: patch.Set(true),
	}.Merge(cur)
	if got.Name != "dtype2" || got.Rank != 300 || got.Description != nil || got.UIOption != nil || !got.Required ||
		got.DefaultValue == nil || *got.DefaultValue != "8" {
		t.Fatalf("merged = %+v", got)
	}
	if got.Key != "--dtype" || got.Category == nil || *got.Category != "perf" || got.Target != runtimevariant.TargetArgs {
		t.Fatalf("the fields left out changed: %+v", got)
	}
	if same := (runtimevariant.PresetUpdateInput{}).Merge(cur); same.Name != cur.Name || *same.DefaultValue != "4" {
		t.Fatalf("an empty input changed the preset: %+v", same)
	}
}

func TestPresetUpdateCheckAgainst(t *testing.T) {
	cur := runtimevariant.Preset{Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueInt, DefaultValue: ptr("4")}
	cases := []struct {
		name string
		in   runtimevariant.PresetUpdateInput
		cur  runtimevariant.Preset
		ok   bool
	}{
		{"unrelated field on a stored row that breaks the rule", runtimevariant.PresetUpdateInput{Rank: patch.Set(1)},
			runtimevariant.Preset{Target: runtimevariant.TargetEnv, ValueType: runtimevariant.ValueFlag}, true},
		{"flag over a default value", runtimevariant.PresetUpdateInput{ValueType: patch.Set(runtimevariant.ValueFlag)}, cur, false},
		{"flag with the default value cleared", runtimevariant.PresetUpdateInput{
			ValueType: patch.Set(runtimevariant.ValueFlag), DefaultValue: patch.Null[string]()}, cur, true},
		{"default value that is not an int", runtimevariant.PresetUpdateInput{DefaultValue: patch.Set("x")}, cur, false},
		{"target env under a flag", runtimevariant.PresetUpdateInput{Target: patch.Set(runtimevariant.TargetEnv)},
			runtimevariant.Preset{Target: runtimevariant.TargetArgs, ValueType: runtimevariant.ValueFlag}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.in.CheckAgainst(c.cur); c.ok != (err == nil) {
				t.Fatalf("CheckAgainst() = %v, want ok %v", err, c.ok)
			}
		})
	}
}
