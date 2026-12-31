package recipe_test

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

const (
	imageA  = `"0199a000-0000-7000-8000-00000000000a"`
	imageB  = `"0199a000-0000-7000-8000-00000000000b"`
	folderA = `"0199a000-0000-7000-8000-00000000000c"`
	folderB = `"0199a000-0000-7000-8000-00000000000d"`
	presetA = `"0199a000-0000-7000-8000-00000000000e"`
	presetB = `"0199a000-0000-7000-8000-00000000000f"`
)

// request reads settings a request writes, which may name folders.
func request(t *testing.T, kind recipe.Kind, raw string) recipe.Settings {
	t.Helper()
	var s recipe.Settings = &recipe.SessionSettings{}
	switch kind {
	case recipe.KindSession:
	case recipe.KindDeployment:
		s = &recipe.DeploymentSettings{}
	case recipe.KindModelDeployment:
		s = &recipe.ModelDeploymentSettings{}
	}
	if err := json.Unmarshal([]byte(raw), s, json.RejectUnknownMembers(true)); err != nil {
		t.Fatal(err)
	}
	return s
}

type mergeCase struct {
	name    string
	kind    recipe.Kind
	common  string
	config  string
	inputs  []recipe.Input
	values  map[string]jsontext.Value
	request string
	// revisionOnly adds a revision.
	revisionOnly bool
	want         string
	missing      []string
	changed      []string
}

func (tc mergeCase) merge(t *testing.T) (recipe.Merged, error) {
	t.Helper()
	in := recipe.MergeInput{
		Common: parse(t, tc.kind, tc.common), Inputs: tc.inputs, Values: tc.values, RevisionOnly: tc.revisionOnly,
	}
	if tc.config != "" {
		in.Configuration = parse(t, tc.kind, tc.config)
	}
	if tc.request != "" {
		in.Request = request(t, tc.kind, tc.request)
	}
	return recipe.Merge(in)
}

func lengthInput() recipe.Input {
	in := textInput("length", "MAX_LENGTH")
	in.Type, in.Default = recipe.InputNumber, jsontext.Value(`8192`)
	return in
}

func modelFolder() recipe.Input {
	in := folderInput("model", "/models")
	in.Required = true
	return in
}

func deletedDefault() recipe.Input {
	in, deleted := modelFolder(), recipe.DeletedReference()
	in.DefaultVFolderID = &deleted
	return in
}

// environ is the environ field of a session, of keys and values in turn.
func environ(pairs ...string) string {
	out := make([]string, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, `{"key":"`+pairs[i]+`","value":"`+pairs[i+1]+`"}`)
	}
	return `"environ":[` + strings.Join(out, ",") + `]`
}

func sessionMergeCases() []mergeCase {
	const kind = recipe.KindSession
	length := []recipe.Input{lengthInput()}
	groups := `{"kernelGroups":[{"role":"main",` + environ("A", "group") + `},{"role":"sub"}],` + environ("B", "top") + `}`
	return []mergeCase{
		{
			name: "user input over default", kind: kind, common: `{}`, inputs: length,
			values:  map[string]jsontext.Value{"length": jsontext.Value(`16384`)},
			want:    `{` + environ("MAX_LENGTH", "16384") + `}`,
			changed: []string{"inputs.length"},
		},
		{
			name: "configuration over default", kind: kind, common: `{}`, config: `{` + environ("MAX_LENGTH", "4096") + `}`,
			inputs: length, want: `{` + environ("MAX_LENGTH", "4096") + `}`,
		},
		{
			name: "default over common", kind: kind, common: `{` + environ("MAX_LENGTH", "1") + `}`,
			inputs: length, values: map[string]jsontext.Value{"length": jsontext.Value(`null`)},
			want: `{` + environ("MAX_LENGTH", "8192") + `}`,
		},
		{
			name: "environment by name, mounts by destination, lists replaced", kind: kind,
			common: `{` + environ("A", "1", "B", "1") + `,"preopenPorts":[80,81],` +
				`"mounts":[{"mountDestination":"/a","mountPermission":"READ_ONLY"}]}`,
			config: `{` + environ("B", "2") + `,"preopenPorts":[90],"mounts":[{"mountDestination":"/b"}]}`,
			request: `{` + environ("C", "3", "A", "1") + `,"mounts":[{"mountDestination":"/a","vfolderId":` + folderA +
				`},{"mountDestination":"/b","vfolderId":` + folderB + `}]}`,
			want: `{` + environ("A", "1", "B", "2", "C", "3") + `,"preopenPorts":[90],"mounts":[` +
				`{"mountDestination":"/a","mountPermission":"READ_ONLY","vfolderId":` + folderA + `},` +
				`{"mountDestination":"/b","vfolderId":` + folderB + `}]}`,
			changed: []string{"environ.C", "mounts./a", "mounts./b"},
		},
		{
			name: "kernel groups of the request replace the three top values", kind: kind,
			common:  `{"clusterSize":2,"imageId":` + imageA + `,"resources":[{"slotName":"cpu","quantity":"1"}]}`,
			request: `{"kernelGroups":[{"role":"main","imageId":` + imageB + `}]}`,
			want:    `{"kernelGroups":[{"role":"main","imageId":` + imageB + `}]}`,
			changed: []string{"kernelGroups"},
		},
		{
			name: "top values go to every group", kind: kind, common: groups, inputs: length,
			request: `{` + environ("C", "request") + `}`,
			want: `{"kernelGroups":[{"role":"main",` + environ("A", "group", "B", "top", "C", "request", "MAX_LENGTH", "8192") +
				`},{"role":"sub",` + environ("B", "top", "C", "request", "MAX_LENGTH", "8192") + `}]}`,
			changed: []string{"environ.C"},
		},
		{
			name: "another session type drops the batch setting", kind: kind,
			common:  `{"sessionType":"BATCH","batch":{"startupCommand":"run"}}`,
			request: `{"sessionType":"INTERACTIVE"}`,
			want:    `{"sessionType":"INTERACTIVE"}`, changed: []string{"sessionType"},
		},
		{
			name: "missing", kind: kind, common: `{"sessionType":"BATCH"}`, inputs: []recipe.Input{modelFolder()},
			want: `{"sessionType":"BATCH"}`, missing: []string{"inputs.model", "batch.startupCommand"},
		},
		{
			name: "deleted default folder is none", kind: kind, common: `{}`,
			inputs: []recipe.Input{deletedDefault()}, want: `{}`, missing: []string{"inputs.model"},
		},
	}
}

func deploymentMergeCases() []mergeCase {
	const kind = recipe.KindModelDeployment
	id := recipe.NewReference(uuid.MustParse(strings.Trim(presetA, `"`)))
	length := recipe.Input{
		Name: "length", Type: recipe.InputNumber, Default: jsontext.Value(`8192`),
		Target: recipe.Target{RuntimeVariantPresetID: &id},
	}
	common := `{"replicaCount":1,"initialRevision":{"runtimeVariantId":` + variantID + `,"imageId":` + imageA + `}}`
	config := `{"initialRevision":{"presetValues":[{"runtimeVariantPresetId":` + presetB + `,"value":"fp8"}]}}`
	presets := `"presetValues":[{"runtimeVariantPresetId":` + presetB + `,"value":"fp8"},` +
		`{"runtimeVariantPresetId":` + presetA + `,"value":"16384"}]`
	return []mergeCase{
		{
			name: "model folder and preset input", kind: kind, common: common, config: config,
			inputs: []recipe.Input{modelFolder(), length},
			values: map[string]jsontext.Value{
				"model": jsontext.Value(folderA), "length": jsontext.Value(`16384.0`),
			},
			request: `{"replicaCount":2}`,
			want: `{"replicaCount":2,"initialRevision":{"runtimeVariantId":` + variantID + `,"imageId":` + imageA +
				`,` + presets + `,"modelMountConfig":{"vfolderId":` + folderA + `}}}`,
			changed: []string{"replicaCount", "inputs.length", "inputs.model"},
		},
		{
			name: "the chosen device of a model revision", kind: kind, common: common, revisionOnly: true,
			inputs:  []recipe.Input{modelFolder()},
			values:  map[string]jsontext.Value{"model": jsontext.Value(folderA)},
			request: `{"initialRevision":{"deviceModelId":` + presetA + `}}`,
			want: `{"initialRevision":{"runtimeVariantId":` + variantID + `,"imageId":` + imageA +
				`,"deviceModelId":` + presetA + `,"modelMountConfig":{"vfolderId":` + folderA + `}}}`,
			changed: []string{"inputs.model"},
		},
		{
			name: "the chosen device of a deployment", kind: recipe.KindDeployment,
			common:  `{"initialRevision":{"imageId":` + imageA + `}}`,
			request: `{"initialRevision":{"deviceModelId":` + presetA + `}}`,
			want:    `{"initialRevision":{"imageId":` + imageA + `,"deviceModelId":` + presetA + `}}`,
		},
		{
			name: "a revision takes no value of the deployment", kind: kind, common: common, revisionOnly: true,
			inputs:  []recipe.Input{modelFolder()},
			want:    `{"initialRevision":{"runtimeVariantId":` + variantID + `,"imageId":` + imageA + `}}`,
			missing: []string{"inputs.model"},
		},
		{
			name: "missing fields", kind: kind, common: `{}`, want: `{}`,
			missing: []string{
				"initialRevision.imageId", "initialRevision.runtimeVariantId", "initialRevision.modelMountConfig.vfolderId",
			},
		},
		{
			name: "another strategy drops the settings", kind: recipe.KindDeployment,
			common:  `{"strategy":"rolling","strategySettings":{"max_surge":{"count":1}}}`,
			request: `{"strategy":"canary","initialRevision":{"imageId":` + imageA + `}}`,
			want:    `{"strategy":"canary","initialRevision":{"imageId":` + imageA + `}}`,
			changed: []string{"initialRevision.imageId", "strategy"},
		},
	}
}

// partialMergeCases are values the create needs that only a part of an object gives, mounts
// with no destination and values a request repeats.
func partialMergeCases() []mergeCase {
	healthCheck := `{"initialRevision":{"imageId":` + imageA + `,"healthCheck":{"path":"/h"},"metricsEndpoint":{}}}`
	presets := `{"initialRevision":{"imageId":` + imageA + `,"runtimeVariantId":` + variantID + `,"presetValues":[{}]}}`
	groups := `[{"role":"main",` + environ("A", "1") + `}]`
	return []mergeCase{
		{
			name: "settings of no strategy stay", kind: recipe.KindDeployment,
			common:  `{"strategySettings":{"max_surge":{"count":1}},"initialRevision":{"imageId":` + imageA + `}}`,
			request: `{"strategy":"rolling"}`,
			want: `{"strategy":"rolling","strategySettings":{"max_surge":{"count":1}},` +
				`"initialRevision":{"imageId":` + imageA + `}}`,
			changed: []string{"strategy"},
		},
		{
			name: "missing in a health check and a metrics endpoint", kind: recipe.KindDeployment,
			common: healthCheck, want: healthCheck,
			missing: []string{
				"initialRevision.healthCheck.port", "initialRevision.metricsEndpoint.port",
				"initialRevision.metricsEndpoint.path",
			},
		},
		{
			name: "missing in a preset value", kind: recipe.KindModelDeployment, common: presets, want: presets,
			missing: []string{
				"initialRevision.presetValues.0.runtimeVariantPresetId", "initialRevision.presetValues.0.value",
				"initialRevision.modelMountConfig.vfolderId",
			},
		},
		{
			name: "an empty destination is no destination", kind: recipe.KindSession,
			common:  `{"mounts":[{"mountDestination":"","subpath":"a"}]}`,
			request: `{"mounts":[{"mountDestination":"","vfolderId":` + folderA + `}]}`,
			want:    `{"mounts":[{"mountDestination":"","vfolderId":` + folderA + `}]}`,
			changed: []string{"mounts"},
		},
		{
			name: "the same kernel groups are no change", kind: recipe.KindSession,
			common:  `{"kernelGroups":` + groups + `,` + environ("B", "2") + `}`,
			request: `{"kernelGroups":` + groups + `}`,
			want:    `{"kernelGroups":[{"role":"main",` + environ("A", "1", "B", "2") + `}]}`,
		},
		{
			name: "the chosen device goes to the groups of a GPU", kind: recipe.KindSession,
			common: `{"kernelGroups":[{"role":"main","resources":[{"slotName":"cuda.device","quantity":"1"}]},` +
				`{"role":"sub"}]}`,
			request: `{"deviceModelId":` + presetA + `}`,
			want: `{"kernelGroups":[{"role":"main","deviceModelId":` + presetA +
				`,"resources":[{"slotName":"cuda.device","quantity":"1"}]},{"role":"sub"}]}`,
		},
		{
			name: "the chosen device of a session without groups", kind: recipe.KindSession,
			common: `{}`, request: `{"deviceModelId":` + presetA + `}`, want: `{"deviceModelId":` + presetA + `}`,
		},
	}
}

// groupedChangeCases are requests over common kernel groups that also write top level values.
func groupedChangeCases() []mergeCase {
	const kind = recipe.KindSession
	main := func(env string) string { return `[{"role":"main",` + env + `},{"role":"sub"}]` }
	common := `{"kernelGroups":` + main(environ("A", "1", "C", "3")) + `,` + environ("B", "2") + `}`
	want := func(mainEnv, subEnv string) string {
		return `{"kernelGroups":[{"role":"main",` + mainEnv + `},{"role":"sub",` + subEnv + `}]}`
	}
	unchanged := want(environ("A", "1", "B", "2", "C", "3"), environ("B", "2"))
	return []mergeCase{
		{
			name: "the same groups and top values are no change", kind: kind, common: common,
			request: `{"kernelGroups":` + main(environ("C", "3", "A", "1")) + `,` + environ("B", "2") + `}`,
			want:    unchanged,
		},
		{
			// The recipe lists B of the configuration after A, the request before it.
			name: "another order of environ is no change", kind: kind,
			common:  `{"kernelGroups":` + main(environ("A", "1", "C", "3")) + `}`,
			config:  `{` + environ("B", "2") + `}`,
			request: `{"kernelGroups":` + main(environ("A", "1", "C", "3")) + `}`,
			want:    unchanged,
		},
		{
			name: "a top value that differs beside the same groups", kind: kind, common: common,
			request: `{"kernelGroups":` + main(environ("A", "1", "C", "3")) + `,` + environ("B", "9") + `}`,
			want:    want(environ("A", "1", "B", "9", "C", "3"), environ("B", "9")),
			changed: []string{"environ.B"},
		},
		{
			name: "a group that differs beside the same top value", kind: kind, common: common,
			request: `{"kernelGroups":` + main(environ("A", "9", "C", "3")) + `,` + environ("B", "2") + `}`,
			want:    want(environ("A", "9", "B", "2", "C", "3"), environ("B", "2")),
			changed: []string{"kernelGroups"},
		},
	}
}

func TestMerge(t *testing.T) {
	cases := append(sessionMergeCases(), deploymentMergeCases()...)
	for _, tc := range append(append(cases, partialMergeCases()...), groupedChangeCases()...) {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.merge(t)
			if err != nil {
				t.Fatal(err)
			}
			if same, err := recipe.Equal(got.Settings, request(t, tc.kind, tc.want)); err != nil || !same {
				raw, _ := recipe.Marshal(got.Settings)
				t.Errorf("settings = %s, %v, want %s", raw, err, tc.want)
			}
			if !slices.Equal(got.Missing, tc.missing) || !slices.Equal(got.Changed, tc.changed) {
				t.Errorf("missing = %v, changed = %v, want %v and %v", got.Missing, got.Changed, tc.missing, tc.changed)
			}
		})
	}
}

func TestMergeBlankBatchCommandIsMissing(t *testing.T) {
	for name, tc := range map[string]struct {
		command string
		missing []string
	}{
		"empty":     {command: `""`, missing: []string{"batch.startupCommand"}},
		"blank":     {command: `" \t\n"`, missing: []string{"batch.startupCommand"}},
		"a command": {command: `" run\n"`},
	} {
		t.Run(name, func(t *testing.T) {
			settings := `{"sessionType":"BATCH","batch":{"startupCommand":` + tc.command + `}}`
			got, err := mergeCase{kind: recipe.KindSession, common: settings, want: settings}.merge(t)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.Missing, tc.missing) || !slices.Equal(got.Unfillable, tc.missing) {
				t.Errorf("missing = %v, unfillable = %v, want %v", got.Missing, got.Unfillable, tc.missing)
			}
		})
	}
}

func TestMergeRejects(t *testing.T) {
	choice := textInput("choice", "C")
	choice.Type, choice.Options = recipe.InputSelect, []string{"x"}
	value := func(name, raw string) map[string]jsontext.Value {
		return map[string]jsontext.Value{name: jsontext.Value(raw)}
	}
	grouped := `{"kernelGroups":[{"role":"main"}]}`
	for _, tc := range []struct {
		want string
		mergeCase
	}{
		{"inputs.other", mergeCase{values: value("other", `1`)}},
		{"inputs.length", mergeCase{inputs: []recipe.Input{lengthInput()}, values: value("length", `"1"`)}},
		{"inputs.choice", mergeCase{inputs: []recipe.Input{choice}, values: value("choice", `"y"`)}},
		{"inputs.model", mergeCase{inputs: []recipe.Input{modelFolder()}, values: value("model", `"x"`)}},
		{"kernelGroups", mergeCase{common: grouped, request: `{"imageId":` + imageA + `}`}},
		{"kernelGroups", mergeCase{common: grouped, config: `{"clusterSize":2}`}},
		{"kernelGroups", mergeCase{common: grouped, request: `{"resources":[]}`}},
		{"deviceModelId", mergeCase{common: grouped, request: `{"deviceModelId":` + presetA + `}`}},
		{"shmem", mergeCase{common: `{"shmem":{"expr":"1k"}}`, request: `{"resources":[{"slotName":"mem","quantity":"1"}]}`}},
	} {
		tc.kind = recipe.KindSession
		if tc.common == "" {
			tc.common = `{}`
		}
		_, err := tc.merge(t)
		if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Merge = %v, want a bad request naming %q", err, tc.want)
		}
	}
}

func TestMergeDeletedReference(t *testing.T) {
	refs := []recipe.PlacedReference{{
		Kind: recipe.ReferenceImage, Path: "imageId", Reference: recipe.DeletedReference(),
	}}
	common, err := recipe.Join(parse(t, recipe.KindSession, `{}`), refs)
	if err != nil {
		t.Fatal(err)
	}
	_, err = recipe.Merge(recipe.MergeInput{Common: common})
	if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), "imageId") {
		t.Errorf("Merge of a deleted image = %v, want a bad request naming it", err)
	}
	for _, raw := range []string{`{"imageId":` + imageA + `}`, `{"kernelGroups":[{"role":"main"}]}`} {
		if _, err := recipe.Merge(recipe.MergeInput{Common: common, Request: parse(t, recipe.KindSession, raw)}); err != nil {
			t.Errorf("Merge with %s = %v, want pass", raw, err)
		}
	}
	// A deleted preset of an input stays only when a value is written to it.
	deleted := recipe.DeletedReference()
	preset := recipe.Input{Name: "p", Type: recipe.InputText, Target: recipe.Target{RuntimeVariantPresetID: &deleted}}
	in := recipe.MergeInput{
		Common: parse(t, recipe.KindModelDeployment, `{}`), Inputs: []recipe.Input{preset},
		Values: map[string]jsontext.Value{"p": jsontext.Value(`"a"`)},
	}
	if _, err := recipe.Merge(in); err == nil {
		t.Error("Merge of a value for a deleted preset, want an error")
	}
	in.Request = parse(t, recipe.KindModelDeployment, `{"initialRevision":{"presetValues":[]}}`)
	if _, err := recipe.Merge(in); err != nil {
		t.Errorf("Merge with presetValues of the request = %v, want pass", err)
	}
}

// Only the request writes the value of an input whose preset was deleted.
func TestMergeDeletedPresetBesideOthers(t *testing.T) {
	deleted := recipe.DeletedReference()
	input := recipe.Input{
		Name: "p", Type: recipe.InputText, Required: true,
		Target: recipe.Target{RuntimeVariantPresetID: &deleted},
	}
	in := recipe.MergeInput{
		Common: parse(t, recipe.KindModelDeployment, `{}`),
		Configuration: parse(t, recipe.KindModelDeployment,
			`{"initialRevision":{"presetValues":[{"runtimeVariantPresetId":`+presetB+`,"value":"a"}]}}`),
		Inputs: []recipe.Input{input},
	}
	got, err := recipe.Merge(in)
	if err != nil || !slices.Contains(got.Missing, "inputs.p") {
		t.Errorf("Merge = %v, missing %v, want inputs.p missing", err, got.Missing)
	}
	in.Inputs[0].Default = jsontext.Value(`"b"`)
	if _, err := recipe.Merge(in); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("Merge of a default for a deleted preset = %v, want a bad request", err)
	}
}
