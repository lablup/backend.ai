package recipe

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/lablup/backend.ai/internal/domain/query"
)

// defaultModelDestination is where the model folder is mounted when none is written, as
// deployment.DefaultModelMountDestination.
const defaultModelDestination = "/models"

// MergeInput is what one create from a recipe is made of. The settings are of one kind.
type MergeInput struct {
	// Common, Configuration and Inputs are those of a checked revision.
	Common        Settings
	Configuration Settings
	Inputs        []Input
	// Values are the JSON values the user gives, by input name. A null is no value.
	Values map[string]jsontext.Value
	// Request is what the request writes, nil for nothing. It is written in one form, in place.
	Request Settings
	// RevisionOnly adds a revision to a deployment: the values of the deployment are left out.
	RevisionOnly bool
	// ListsFrontends leaves out the ingress frontends: the list of the request says the addresses.
	ListsFrontends bool
}

// Merged is the result of Merge. An input is named inputs.<name>, any other value by its path.
type Merged struct {
	Settings Settings
	// Missing are the required values nothing gives.
	Missing []string
	// Unfillable are the values of Missing that are not inputs and that no input gives.
	Unfillable []string
	// Changed are the values the request or the user writes differently from the recipe.
	Changed []string
}

// Merge returns the settings of a create. The package documentation holds the rules.
func Merge(in MergeInput) (Merged, error) {
	values, err := userValues(in.Inputs, in.Values)
	if err != nil {
		return Merged{}, err
	}
	if err := checkRequest(in.Request); err != nil {
		return Merged{}, err
	}
	m := merger{in: in}
	recipeLayers, listedOver, err := m.layers(in.Common, in.Configuration)
	if err != nil {
		return Merged{}, err
	}
	layers, _, err := m.layers(in.Common, in.Configuration, in.Request)
	if err != nil {
		return Merged{}, err
	}
	recipe, err := m.build(recipeLayers, nil)
	if err != nil {
		return Merged{}, err
	}
	final, err := m.build(layers, values)
	if err != nil {
		return Merged{}, err
	}
	out := Merged{Missing: final.missing}
	if in.Request != nil {
		// Without the values of the user, which are named by their inputs.
		requested, err := m.build(layers, nil)
		if err != nil {
			return Merged{}, err
		}
		before, err := m.canonical(recipe.tree)
		if err != nil {
			return Merged{}, err
		}
		after, err := m.canonical(requested.tree)
		if err != nil {
			return Merged{}, err
		}
		out.Changed = changedFields(before, after, layers[len(layers)-1])
	}
	if listedOver {
		out.Changed = append(out.Changed, "ingressFrontends")
		slices.Sort(out.Changed)
	}
	for _, name := range slices.Sorted(maps.Keys(final.applied)) {
		if !recipe.holds(final.applied[name], values[name]) {
			out.Changed = append(out.Changed, "inputs."+name)
		}
	}
	if out.Settings, err = m.decode(final.tree); err != nil {
		return Merged{}, err
	}
	fields := missingFields(final, out.Settings)
	out.Missing = append(out.Missing, fields...)
	out.Unfillable = final.unfillable(out.Settings, fields)
	return out, nil
}

// checkRequest checks what the request writes and writes it in one form, in place.
func checkRequest(request Settings) error {
	if request == nil {
		return nil
	}
	c := &checker{path: "request: "}
	request.normalize(c)
	return c.err
}

// userValues checks the values of the user and writes each as the text it is put as.
func userValues(inputs []Input, given map[string]jsontext.Value) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(given)) {
		i := slices.IndexFunc(inputs, func(in Input) bool { return in.Name == name })
		if i < 0 {
			return nil, invalid("inputs." + name + ": the recipe has no such input")
		}
		if given[name].Kind() == 'n' {
			continue
		}
		text, err := inputText(inputs[i], given[name])
		if err != nil {
			return nil, err
		}
		out[name] = text
	}
	return out, nil
}

func inputText(in Input, raw jsontext.Value) (string, error) {
	fail := func(msg string) (string, error) { return "", invalid("inputs." + in.Name + ": " + msg) }
	if in.Type == InputNumber {
		if raw.Kind() != '0' || !query.Decimal(string(raw)).Valid() {
			return fail("the value is a number without an exponent")
		}
		return shortNumber(string(raw)), nil
	}
	if in.Type == InputBoolean {
		if raw.Kind() != 't' && raw.Kind() != 'f' {
			return fail("the value is true or false")
		}
		return string(raw), nil
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return fail("the value is a text")
	}
	if in.Type == InputSelect && !slices.Contains(in.Options, text) {
		return fail("the value is not one of the options")
	}
	if in.Type == InputVFolder {
		var folder Reference
		if err := folder.UnmarshalJSON(raw); err != nil {
			return fail(err.Error())
		}
		id, _ := folder.ID()
		return id.String(), nil
	}
	return text, nil
}

// defaultText is the default of an input; false for none and for a deleted folder.
func defaultText(in Input) (string, bool, error) {
	if in.Type == InputVFolder {
		if in.DefaultVFolderID == nil {
			return "", false, nil
		}
		id, ok := in.DefaultVFolderID.ID()
		return id.String(), ok, nil
	}
	if len(in.Default) == 0 {
		return "", false, nil
	}
	text, err := inputText(in, in.Default)
	return text, err == nil, err
}

type merger struct{ in MergeInput }

// layers are the settings written as trees, from the lowest; a nil one is empty. With a list of
// ingress frontends of the request they have none, and the result reports whether one had a list.
func (m merger) layers(settings ...Settings) ([]tree, bool, error) {
	listedOver := false
	out := make([]tree, len(settings))
	for i, s := range settings {
		out[i] = tree{}
		if s == nil {
			continue
		}
		raw, err := Marshal(s)
		if err != nil {
			return nil, false, err
		}
		if err := json.Unmarshal(raw, &out[i]); err != nil {
			return nil, false, fmt.Errorf("read recipe settings: %w", err)
		}
		if m.in.RevisionOnly {
			for _, key := range []string{"tags", "ingressFrontends", "replicaCount", "strategy", "strategySettings", "revisionHistoryLimit"} {
				delete(out[i], key)
			}
		}
		if _, ok := out[i]["ingressFrontends"]; ok && m.in.ListsFrontends {
			delete(out[i], "ingressFrontends")
			listedOver = true
		}
	}
	return out, listedOver, nil
}

// canonical writes a merged tree in the form of checked settings, so that two merges compare.
// A tree the checks refuse is written too: decode checks the result.
func (m merger) canonical(merged tree) (tree, error) {
	s := emptySettings(m.in.Common)
	if err := json.Unmarshal(merged.raw(), s); err != nil {
		return nil, invalid(err.Error())
	}
	s.normalize(&checker{})
	raw, err := Marshal(s)
	if err != nil {
		return nil, err
	}
	return readTree(raw), nil
}

// built is the merge of the layers with the inputs put in.
type built struct {
	tree tree
	// holders are where the targets of the inputs are: the kernel groups, the top level of a
	// session without them, or the initial revision.
	holders []tree
	// applied are the targets of the values of the user that are used.
	applied map[string]target
	missing []string
	// needed names the optional inputs without a value that alone fill a value the create
	// cannot do without.
	needed []string
	// targets are those of all the inputs.
	targets []target
	// modelAsked is true when a missing input goes to the model folder.
	modelAsked bool
}

// target is where an input goes in a holder.
type target struct {
	input Input
	// model is a vfolder input that goes to the model folder.
	model bool
	// session holds environment variables as a list, the other kinds as an object.
	session bool
}

// build merges the layers common, configuration and, when there are three, request.
func (m merger) build(layers []tree, values map[string]string) (built, error) {
	s, err := mergeLayers(layers)
	merged, views := s.tree, s.views
	if err != nil {
		return built{}, err
	}
	out := built{tree: merged, applied: map[string]target{}}
	_, session := m.in.Common.(*SessionSettings)
	switch groups := merged.list("kernelGroups"); {
	case !session:
		out.holders = []tree{merged.object("initialRevision")}
		for i := range views {
			views[i] = []tree{layers[i].object("initialRevision")}
		}
	case groups != nil:
		out.holders = groups
	default:
		out.holders = []tree{merged}
	}
	destination := m.modelDestination(layers[:2])
	for _, in := range m.in.Inputs {
		t := target{input: in, session: session}
		_, model := m.in.Common.(*ModelDeploymentSettings)
		t.model = model && in.Target.MountDestination != nil && *in.Target.MountDestination == destination
		fallback, hasDefault, err := defaultText(in)
		if err != nil {
			return built{}, err
		}
		out.targets = append(out.targets, t)
		value, given := values[in.Name]
		found := false
		for i, holder := range out.holders {
			if len(layers) > 2 && t.requested(views[2][i]) {
				found = true
				continue
			}
			switch {
			case given:
				t.put(holder, value)
				out.applied[in.Name] = t
			case hasDefault && !t.written(views[1][i]):
				t.put(holder, fallback)
			}
			found = found || t.written(holder)
		}
		if in.Required && !found {
			out.missing = append(out.missing, "inputs."+in.Name)
			out.modelAsked = out.modelAsked || t.model
		} else if !found && !session && t.needed(out.holders[0]) {
			out.needed = append(out.needed, in.Name)
		}
	}
	if !session {
		if revision := out.holders[0]; len(revision) > 0 {
			merged.set("initialRevision", revision)
		}
	} else if merged.list("kernelGroups") != nil {
		merged.setList("kernelGroups", out.holders)
	}
	return out, nil
}

// modelDestination is where the recipe mounts the model folder. As for the create, an empty
// destination, which a configuration may write over the common one, is the default.
func (m merger) modelDestination(layers []tree) string {
	out := ""
	for _, l := range layers {
		mount := l.object("initialRevision").object("modelMountConfig")
		if _, ok := mount["mountDestination"]; ok {
			out = mount.text("mountDestination")
		}
	}
	if out == "" {
		return defaultModelDestination
	}
	return out
}

// holds reports whether every holder has the value at the target.
func (b built) holds(t target, value string) bool {
	return !slices.ContainsFunc(b.holders, func(h tree) bool {
		got, ok := t.read(h)
		return !ok || got != value
	})
}

// decode reads the merged tree back as settings of the kind and checks them.
func (m merger) decode(merged tree) (Settings, error) {
	dropMountsWithoutFolder(merged)
	if _, ok := merged["initialRevision"]; ok {
		r := merged.object("initialRevision")
		dropMountsWithoutFolder(r)
		merged.set("initialRevision", r)
	}
	if groups := merged.list("kernelGroups"); groups != nil {
		for _, g := range groups {
			dropMountsWithoutFolder(g)
		}
		merged.setList("kernelGroups", groups)
	}
	raw := merged.raw()
	if paths := deletedPaths(raw, ""); len(paths) > 0 {
		return nil, invalid(paths[0] + ": the recipe refers to a deleted entity: write another value")
	}
	out := emptySettings(m.in.Common)
	if err := json.Unmarshal(raw, out, json.RejectUnknownMembers(true)); err != nil {
		return nil, invalid(err.Error())
	}
	c := &checker{}
	out.normalize(c)
	c.gpu(out.resources())
	return out, c.err
}

func dropMountsWithoutFolder(holder tree) {
	mounts := holder.list("mounts")
	if mounts == nil {
		return
	}
	kept := slices.DeleteFunc(mounts, func(mount tree) bool { return mount["vfolderId"] == nil })
	if len(kept) == 0 {
		delete(holder, "mounts")
		return
	}
	holder.setList("mounts", kept)
}

// deletedPaths are the references written as null, the form of a deleted one.
func deletedPaths(v jsontext.Value, path string) []string {
	var out []string
	for i, item := range readList(v) {
		name := item.text("role")
		if name == "" {
			name = strconv.Itoa(i)
		}
		out = append(out, deletedPaths(item.raw(), path+name+".")...)
	}
	object := readTree(v)
	for _, key := range slices.Sorted(maps.Keys(object)) {
		switch key {
		case "imageId", "runtimeVariantId", "runtimeVariantPresetId", "ingressGatewayGroupId":
			if object[key].Kind() == 'n' {
				out = append(out, path+key)
			}
		case "environ", "resourceOpts", "strategySettings", "modelDefinition":
		default:
			out = append(out, deletedPaths(object[key], path+key+".")...)
		}
	}
	return out
}

// unfillable returns the fields no input of the revision gives.
func (b built) unfillable(s Settings, fields []string) []string {
	given := map[string]bool{}
	for _, t := range b.targets {
		if t.model {
			given["initialRevision.modelMountConfig.vfolderId"] = true
		}
		model, ok := s.(*ModelDeploymentSettings)
		if !ok || model.InitialRevision == nil || t.input.Target.RuntimeVariantPresetID == nil {
			continue
		}
		preset, _ := t.input.Target.RuntimeVariantPresetID.ID()
		for i, v := range model.InitialRevision.PresetValues {
			if v.RuntimeVariantPresetID == nil {
				continue
			}
			if id, ok := v.RuntimeVariantPresetID.ID(); ok && id == preset {
				given["initialRevision.presetValues."+strconv.Itoa(i)+".value"] = true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(fields), func(f string) bool { return given[f] })
}

// missingFields are the fields the create of the kind cannot do without and no default fills.
func missingFields(final built, s Settings) []string {
	var out []string
	need := func(ok bool, path string) {
		if !ok {
			out = append(out, path)
		}
	}
	switch s := s.(type) {
	case *SessionSettings:
		batch := s.SessionType != nil && *s.SessionType == "BATCH"
		need(!batch || (s.Batch != nil && s.Batch.StartupCommand != nil && strings.TrimSpace(*s.Batch.StartupCommand) != ""),
			"batch.startupCommand")
		need(s.Batch == nil || s.SessionType != nil, "sessionType")
		need(s.Interpolation == nil || len(s.Interpolation.Delimiters) > 0, "interpolation.delimiters")
	case *DeploymentSettings:
		r := s.InitialRevision
		need(r != nil && r.ImageID != nil, "initialRevision.imageId")
		if r != nil && r.HealthCheck != nil {
			need(r.HealthCheck.Port != nil, "initialRevision.healthCheck.port")
		}
		if r != nil && r.MetricsEndpoint != nil {
			need(r.MetricsEndpoint.Port != nil, "initialRevision.metricsEndpoint.port")
			need(r.MetricsEndpoint.Path != nil, "initialRevision.metricsEndpoint.path")
		}
	case *ModelDeploymentSettings:
		r := s.InitialRevision
		need(r != nil && r.ImageID != nil, "initialRevision.imageId")
		need(r != nil && r.RuntimeVariantID != nil, "initialRevision.runtimeVariantId")
		if r != nil {
			for i, v := range r.PresetValues {
				path := "initialRevision.presetValues." + strconv.Itoa(i)
				need(v.RuntimeVariantPresetID != nil, path+".runtimeVariantPresetId")
				need(v.Value != nil, path+".value")
			}
		}
		// A missing input of the model folder is named instead of the field.
		need(final.modelAsked || (r != nil && r.ModelMountConfig != nil && r.ModelMountConfig.VFolderID != nil),
			"initialRevision.modelMountConfig.vfolderId")
	}
	return out
}
