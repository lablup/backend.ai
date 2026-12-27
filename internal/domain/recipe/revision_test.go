package recipe_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	devicemodelentity "github.com/lablup/backend.ai/internal/domain/entity/devicemodel"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

const (
	cpuSettings = `{"initialRevision":{"resourceSlots":[{"slotName":"cpu","quantity":"1"}]}}`
	gpuSettings = `{"initialRevision":{"resourceSlots":[{"slotName":"cuda.device","quantity":"1"}]}}`
	variantID   = `"0199a000-0000-7000-8000-000000000001"`
)

func device(t *testing.T) devicemodelentity.DeviceModelID {
	t.Helper()
	var id devicemodelentity.DeviceModelID
	if err := id.Scan(uuid.Must(uuid.NewV7()).String()); err != nil {
		t.Fatal(err)
	}
	return id
}

// revision is a model deployment revision that passes, with a GPU in the common settings.
func revision(t *testing.T) recipe.Revision {
	t.Helper()
	common := `{"initialRevision":{"runtimeVariantId":` + variantID +
		`,"resourceSlots":[{"slotName":"cuda.device","quantity":"1"}]}}`
	return recipe.Revision{
		Common: parse(t, recipe.KindModelDeployment, common),
		Configurations: []recipe.Configuration{{
			Name: "a", Order: 1,
			Condition: recipe.DeviceCondition{
				Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{device(t)},
			},
		}},
	}
}

func textInput(name, env string) recipe.Input {
	return recipe.Input{Name: name, Type: recipe.InputText, Target: recipe.Target{Environ: &env}}
}

func folderInput(name, dest string) recipe.Input {
	return recipe.Input{Name: name, Type: recipe.InputVFolder, Target: recipe.Target{MountDestination: &dest}}
}

func newReference() *recipe.Reference {
	r := recipe.NewReference(uuid.Must(uuid.NewV7()))
	return &r
}

type rejected struct {
	// want is what the message names.
	want   string
	change func(t *testing.T, r *recipe.Revision)
}

func conditionCases() []rejected {
	cpu := recipe.DeviceCondition{Type: recipe.ConditionCPU}
	generic := func(memory string) recipe.DeviceCondition {
		return recipe.DeviceCondition{Type: recipe.ConditionGeneric, MinMemory: &recipe.Size{Expr: memory}}
	}
	override := func(t *testing.T, r *recipe.Revision, raw string) {
		t.Helper()
		r.Configurations[0].Settings = parse(t, recipe.KindModelDeployment, raw)
	}
	return []rejected{
		{"a CPU configuration", func(_ *testing.T, r *recipe.Revision) { r.Configurations[0].Condition = cpu }},
		{"a CPU configuration", func(t *testing.T, r *recipe.Revision) {
			r.Common = parse(t, recipe.KindModelDeployment, cpuSettings)
			override(t, r, gpuSettings)
			r.Configurations[0].Condition = cpu
		}},
		{"requests one", func(t *testing.T, r *recipe.Revision) { r.Common = parse(t, recipe.KindModelDeployment, cpuSettings) }},
		{"requests one", func(t *testing.T, r *recipe.Revision) { override(t, r, cpuSettings) }},
		{"requests one", func(t *testing.T, r *recipe.Revision) {
			override(t, r, `{"initialRevision":{"resourceSlots":[]}}`)
			r.Configurations[0].Condition = generic("1g")
		}},
		{"runtime variant is written", func(t *testing.T, r *recipe.Revision) {
			override(t, r, `{"initialRevision":{"runtimeVariantId":`+variantID+`}}`)
		}},
		{"another kind", func(t *testing.T, r *recipe.Revision) {
			r.Configurations[0].Settings = parse(t, recipe.KindDeployment, `{}`)
		}},
		{"names a device model", func(_ *testing.T, r *recipe.Revision) { r.Configurations[0].Condition.DeviceModelIDs = nil }},
		{"named twice", func(_ *testing.T, r *recipe.Revision) {
			ids := r.Configurations[0].Condition.DeviceModelIDs
			r.Configurations[0].Condition.DeviceModelIDs = append(ids, ids[0])
		}},
		{"positive size", func(_ *testing.T, r *recipe.Revision) { r.Configurations[0].Condition = generic("0") }},
	}
}

func listCases() []rejected {
	add := func(r *recipe.Revision, name string, order int32) {
		g := r.Configurations[0]
		g.Name, g.Order = name, order
		r.Configurations = append(r.Configurations, g)
	}
	return []rejected{
		{"1 to 20", func(_ *testing.T, r *recipe.Revision) { r.Configurations = nil }},
		{"1 to 20", func(_ *testing.T, r *recipe.Revision) {
			for i := range int32(20) {
				add(r, "n"+strconv.Itoa(int(i)), i+2)
			}
		}},
		{"name is given twice", func(_ *testing.T, r *recipe.Revision) { add(r, "a", 2) }},
		{"order 1", func(_ *testing.T, r *recipe.Revision) { add(r, "b", 1) }},
		{"reason", func(t *testing.T, r *recipe.Revision) {
			r.Unsupported = []recipe.UnsupportedDevice{{DeviceModelID: device(t), Reason: " "}}
		}},
		{"names the device model", func(_ *testing.T, r *recipe.Revision) {
			id := r.Configurations[0].Condition.DeviceModelIDs[0]
			r.Unsupported = []recipe.UnsupportedDevice{{DeviceModelID: id, Reason: "slow"}}
		}},
		{"given twice", func(t *testing.T, r *recipe.Revision) {
			d := recipe.UnsupportedDevice{DeviceModelID: device(t), Reason: "slow"}
			r.Unsupported = []recipe.UnsupportedDevice{d, d}
		}},
	}
}

// commonGroups are common settings with kernel groups and a configuration of a GPU.
func commonGroups(t *testing.T, r *recipe.Revision, config string) {
	t.Helper()
	r.Common = parse(t, recipe.KindSession,
		`{"kernelGroups":[{"role":"main","resources":[{"slotName":"cuda.device","quantity":"1"}]}]}`)
	r.Configurations[0].Settings = parse(t, recipe.KindSession, config)
}

func groupCases() []rejected {
	change := func(config string) func(*testing.T, *recipe.Revision) {
		return func(t *testing.T, r *recipe.Revision) { commonGroups(t, r, config) }
	}
	return []rejected{
		{"the common settings have kernelGroups", change(`{"resources":[{"slotName":"cpu","quantity":"1"}]}`)},
		{"the common settings have kernelGroups", change(`{"clusterSize":2}`)},
		{"the common settings have kernelGroups", change(`{"resources":[]}`)},
		{"port 2000 is reserved", func(t *testing.T, r *recipe.Revision) {
			r.Common = parse(t, recipe.KindSession, `{"kernelGroups":[{"role":"main"}]}`)
			r.Common.(*recipe.SessionSettings).PreopenPorts = []int32{2000}
			r.Configurations[0].Settings = nil
			r.Configurations[0].Condition = recipe.DeviceCondition{Type: recipe.ConditionCPU}
		}},
		{"the model folder is mounted there", func(t *testing.T, r *recipe.Revision) {
			r.Common = parse(t, recipe.KindModelDeployment, `{"initialRevision":{"modelMountConfig":{"mountDestination":"/c"},`+
				`"resourceSlots":[{"slotName":"cuda.device","quantity":"1"}]}}`)
			r.Configurations[0].Settings = parse(t, recipe.KindModelDeployment, `{"initialRevision":{`+
				`"modelMountConfig":{"mountDestination":""},"mounts":[{"mountDestination":"/models"}]}}`)
			r.Inputs = []recipe.Input{folderInput("m", "/models")}
		}},
		{"the model folder is mounted there", func(t *testing.T, r *recipe.Revision) {
			r.Configurations[0].Settings = parse(t, recipe.KindModelDeployment,
				`{"initialRevision":{"mounts":[{"mountDestination":"/models","subpath":"a"}]}}`)
			r.Inputs = []recipe.Input{folderInput("m", "/models")}
		}},
		{"no empty device model", func(_ *testing.T, r *recipe.Revision) {
			r.Configurations[0].Condition.DeviceModelIDs = []devicemodelentity.DeviceModelID{{}}
		}},
	}
}

func inputCases() []rejected {
	inputs := func(in ...recipe.Input) func(*testing.T, *recipe.Revision) {
		return func(_ *testing.T, r *recipe.Revision) { r.Inputs = in }
	}
	public := folderInput("m", "/models")
	public.DefaultVFolderID = newReference()
	envFolder := textInput("a", "X")
	envFolder.Type = recipe.InputVFolder
	mountText := folderInput("a", "/m")
	mountText.Type = recipe.InputText
	preset := recipe.Input{Name: "a", Type: recipe.InputText, Target: recipe.Target{RuntimeVariantPresetID: newReference()}}
	return []rejected{
		{"no default folder", func(_ *testing.T, r *recipe.Revision) { r.Public, r.Inputs = true, []recipe.Input{public} }},
		{"inputs.b: another input", inputs(textInput("a", "X"), textInput("b", "X"))},
		{"another input", inputs(folderInput("a", "/m"), folderInput("b", "/m"))},
		{"another input", inputs(preset, recipe.Input{Name: "b", Type: recipe.InputText, Target: preset.Target})},
		{"name is given twice", inputs(textInput("a", "X"), textInput("a", "Y"))},
		{"target is one of", inputs(recipe.Input{Name: "a", Type: recipe.InputText})},
		{"goes to a mount", inputs(envFolder)},
		{"goes to a mount", inputs(mountText)},
		{"needs a model deployment", func(t *testing.T, r *recipe.Revision) {
			r.Common = parse(t, recipe.KindModelDeployment, gpuSettings)
			r.Inputs = []recipe.Input{preset}
		}},
	}
}

func TestCheckRejects(t *testing.T) {
	cases := append(conditionCases(), listCases()...)
	for _, tc := range append(append(cases, inputCases()...), groupCases()...) {
		r := revision(t)
		tc.change(t, &r)
		err := r.Check()
		if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Check = %v, want a bad request naming %q", err, tc.want)
		}
	}
}

func TestCheckDefault(t *testing.T) {
	for _, tc := range []struct {
		typ  recipe.InputType
		raw  string
		want bool
	}{
		{recipe.InputText, `"a"`, true},
		{recipe.InputText, `1`, false},
		{recipe.InputNumber, `-12345678901234567890.5`, true},
		{recipe.InputNumber, `"1"`, false},
		{recipe.InputNumber, `1e3`, false},
		{recipe.InputBoolean, `false`, true},
		{recipe.InputBoolean, `0`, false},
		{recipe.InputSelect, `"x"`, true},
		{recipe.InputSelect, `"y"`, false},
		{recipe.InputVFolder, `"x"`, false},
	} {
		in := textInput("a", "X")
		if tc.typ == recipe.InputVFolder {
			in = folderInput("a", "/m")
		}
		in.Type, in.Default = tc.typ, jsontext.Value(tc.raw)
		if tc.typ == recipe.InputSelect {
			in.Options = []string{"x"}
		}
		r := revision(t)
		r.Inputs = []recipe.Input{in}
		if err := r.Check(); (err == nil) != tc.want {
			t.Errorf("%s default %s: Check = %v, want pass %v", tc.typ, tc.raw, err, tc.want)
		}
	}
}

// checked returns a checked revision with a default folder, a select input and a preset input.
func checked(t *testing.T, ids []devicemodelentity.DeviceModelID) recipe.Revision {
	t.Helper()
	folder := folderInput("m", "/models")
	folder.DefaultVFolderID = newReference()
	choice := textInput("c", "C")
	choice.Type, choice.Options = recipe.InputSelect, []string{"x", "y"}
	preset := recipe.Input{
		Name: "p", Type: recipe.InputNumber, Default: jsontext.Value(`1.50`),
		Target: recipe.Target{RuntimeVariantPresetID: newReference()},
	}
	r := revision(t)
	r.Inputs = []recipe.Input{folder, choice, preset}
	r.Configurations[0].Condition.DeviceModelIDs = ids
	if err := r.Check(); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestCheckedRevisionStoresNoID(t *testing.T) {
	r := checked(t, []devicemodelentity.DeviceModelID{device(t)})
	stored, refs := recipe.SplitInputs(r.Inputs)
	raw, err := json.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	condition, err := json.Marshal(r.Configurations[0].Condition)
	if err != nil {
		t.Fatal(err)
	}
	if id := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-`); id.Match(raw) || id.Match(condition) || len(refs) != 2 {
		t.Errorf("stored = %s, %s with %d references, want no id and 2", raw, condition, len(refs))
	}
	var read []recipe.Input
	if err := json.Unmarshal(raw, &read, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	joined, err := recipe.JoinInputs(read, refs)
	if err != nil {
		t.Fatal(err)
	}
	if same, err := recipe.EqualInputs(r.Inputs, joined); err != nil || !same {
		t.Errorf("joined inputs differ: %v", err)
	}
}

func TestCheckedRevisionCompares(t *testing.T) {
	ids := []devicemodelentity.DeviceModelID{device(t), device(t)}
	r := checked(t, []devicemodelentity.DeviceModelID{ids[1], ids[0]})
	other := r.Inputs[1]
	other.Options = []string{"y", "x"}
	number := r.Inputs[2]
	number.Default = jsontext.Value(`1.5`)
	if same, err := recipe.EqualInputs(r.Inputs, []recipe.Input{number, other, r.Inputs[0]}); err != nil || !same {
		t.Errorf("inputs in another order differ: %v", err)
	}
	if same, err := recipe.EqualInputs(r.Inputs, r.Inputs[:2]); err != nil || same {
		t.Errorf("fewer inputs are equal: %v", err)
	}
	want := recipe.DeviceCondition{Type: recipe.ConditionNamed, DeviceModelIDs: ids}
	if got := r.Configurations[0].Condition; !got.Equal(want) {
		t.Errorf("conditions of the same models differ: %v and %v", got, want)
	}
	reversed := recipe.DeviceCondition{
		Type: recipe.ConditionNamed, DeviceModelIDs: []devicemodelentity.DeviceModelID{ids[1], ids[0]},
	}
	if !reversed.Equal(want) {
		t.Errorf("conditions of the models in another order differ")
	}
	deleted, none := folderInput("m", "/m"), folderInput("m", "/m")
	ref := recipe.DeletedReference()
	deleted.DefaultVFolderID, deleted.Options = &ref, []string{}
	for _, pair := range [][2][]recipe.Input{{{deleted}, {none}}, {nil, {}}} {
		if same, err := recipe.EqualInputs(pair[0], pair[1]); err != nil || !same {
			t.Errorf("EqualInputs(%v, %v) = %v, %v, want equal", pair[0], pair[1], same, err)
		}
	}
}
