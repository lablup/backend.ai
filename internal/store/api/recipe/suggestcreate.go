package recipestore

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/image"
	"github.com/lablup/backend.ai/internal/domain/recipe"
	"github.com/lablup/backend.ai/internal/domain/session"
	sqlgen "github.com/lablup/backend.ai/internal/store/api/recipe/internal/sqlgen"
)

// createRefusal is why the create of the kind rejects the values of the settings together, empty
// when it takes them. Of a session it judges the ingress gateway groups; the apps depend on the
// image of the resource group (appRefusal). A recipe keeps such values, as
// the request of a start may write the ones that are missing or do not fit: the settings of a
// start hold them.
func (f suggestFacts) createRefusal(effective recipe.Effective) string {
	settings := effective.Settings
	var values recipe.DeploymentValues
	var ports []deployment.Port
	// served is false where the ports are not known.
	served := true
	// fromFiles is true where they are those of the files of the model folder.
	fromFiles := false
	switch s := settings.(type) {
	case *recipe.SessionSettings:
		return f.sessionGroupRefusal(s)
	case *recipe.DeploymentSettings:
		values = s.DeploymentValues
		if r := s.InitialRevision; r != nil {
			var why string
			if ports, why = servingRefusal(r); why != "" {
				return why
			}
		}
	case *recipe.ModelDeploymentSettings:
		values = s.DeploymentValues
		served = false
		if r := s.InitialRevision; r != nil {
			if why := f.presetRefusal(r, effective); why != "" {
				return why
			}
			serving, why := f.modelServing(r, effective)
			if why != "" {
				return why
			}
			if serving != nil {
				ports, served = serving.Ports, true
			}
			variant, found := f.writtenVariant(r, effective)
			fromFiles = found && variant.ReadsVfolderConfigFiles
		}
	default:
		return ""
	}
	// An added revision takes no value of the deployment.
	if f.target.only != nil {
		return ""
	}
	strategy := deployment.StrategyRolling
	if values.Strategy != nil {
		strategy = *values.Strategy
	}
	if err := deployment.CheckStrategy(errcode.Create, strategy, values.StrategySettings); err != nil {
		return errcode.Reason(err)
	}
	// The ports of a model definition are preopen ones, so those read from the files can have an
	// address whatever they are.
	addressable := fromFiles || (served && (deployment.RevisionPorts{Ports: ports}).Addressable(nil))
	listed := values.Frontends()
	// With no list of the recipe nor of the request, the create makes one frontend in the
	// default authenticated group when the first port can have an address.
	if listed == nil {
		if addressable {
			return f.defaultRefusal
		}
		return ""
	}
	return f.frontendRefusal(listed, ports, served)
}

// frontendRefusal is why the create refuses the list of the recipe, judged as the create does
// (deployment.ListedFrontends). The ports of a deployment whose ports are not known are not
// judged.
func (f suggestFacts) frontendRefusal(listed []recipe.Frontend, ports []deployment.Port, served bool) string {
	allowed := func(group ingressgatewaygroupentity.IngressGatewayGroupID) error {
		if !f.allowedGroups[group] {
			return errcode.NewEntity(deployment.Type(), errcode.Create, errcode.InvalidInput).
				WithMsg("the domain and the project of the target do not both allow the ingress gateway group")
		}
		return nil
	}
	items := make([]deployment.ComponentFrontend, len(listed))
	for i, item := range listed {
		items[i] = deployment.ComponentFrontend(item)
	}
	var err error
	if served {
		judged := deployment.ListedFrontends{Items: items, Serving: []deployment.RevisionPorts{{Ports: ports}}, Allowed: allowed}
		_, err = judged.Settle()
	} else {
		for _, item := range items {
			err = cmp.Or(err, allowed(item.GroupID))
		}
	}
	if err != nil {
		return errcode.Reason(err)
	}
	return ""
}

// sessionGroupRefusal is why the session create refuses a group of the list of the recipe.
func (f suggestFacts) sessionGroupRefusal(s *recipe.SessionSettings) string {
	for i, item := range s.Frontends() {
		if !f.allowedGroups[item.GroupID] {
			return errcode.Reason(session.FrontendNotAllowed(i))
		}
	}
	return ""
}

// appRefusal is why the session create refuses an app of the list of the recipe for the main
// kernel group of the workload, judged as the create does (session.PlanFrontends). The image of
// each group of w is a usable one.
func (f suggestFacts) appRefusal(settings recipe.Settings, w workload) string {
	s, ok := settings.(*recipe.SessionSettings)
	if !ok || len(s.IngressFrontends) == 0 {
		return ""
	}
	listed := s.Frontends()
	items := make([]session.AppFrontendInput, len(listed))
	for i, item := range listed {
		items[i] = session.AppFrontendInput{AppName: item.AppName, GroupID: item.GroupID}
	}
	for _, g := range w.groups {
		if !g.main {
			continue
		}
		// The apps the create keeps of the session.
		var declared []session.App
		for _, p := range image.ServicePorts(f.servicePorts[*g.image]) {
			declared = append(declared, session.ImageApp(p.Name, p.Protocol, p.Port))
		}
		if _, err := session.PlanFrontends(session.Apps(g.preopenPorts, declared), items); err != nil {
			return errcode.Reason(err)
		}
	}
	return ""
}

// servingRefusal checks the health check and the metrics endpoint against the ports as the
// create does, and returns the ports.
func servingRefusal(r *recipe.DeploymentRevision) ([]deployment.Port, string) {
	var in deployment.RevisionInput
	for _, p := range r.Ports {
		in.Ports = append(in.Ports, deployment.Port{Port: p.Port, Protocol: deployment.PortProtocol(strings.ToLower(p.Protocol))})
	}
	if h := r.HealthCheck; h != nil {
		if h.Port == nil {
			return nil, "the health check has no port"
		}
		in.HealthCheck = &deployment.HealthCheckInput{Port: *h.Port}
	}
	if m := r.MetricsEndpoint; m != nil {
		if m.Port == nil || m.Path == nil {
			return nil, "the metrics endpoint has no port or no path"
		}
		in.MetricsEndpoint = &deployment.MetricsEndpoint{Port: *m.Port, Path: *m.Path}
	}
	if err := in.Validate(errcode.Create); err != nil {
		return nil, errcode.Reason(err)
	}
	return in.Ports, ""
}

// presetRefusal checks the runtime variant presets of presetValues and of the empty inputs:
// each is of the runtime variant. A variant the request still has to give is not judged.
func (f suggestFacts) presetRefusal(r *recipe.ModelRevision, effective recipe.Effective) string {
	id := func(ref *recipe.Reference) (uuid.UUID, bool) {
		if ref == nil {
			return uuid.Nil, false
		}
		return ref.ID()
	}
	// The presets the start writes a value for: those of presetValues and of the inputs to give.
	var written []uuid.UUID
	for _, in := range f.inputs {
		preset := in.Target.RuntimeVariantPresetID
		if preset == nil {
			continue
		}
		presetID, ok := preset.ID()
		// A deleted preset has no id and no variant. A deleted reference of the settings excludes
		// the configuration instead.
		if slices.Contains(effective.EmptyInputs, in.Name) && (ok || len(effective.DeletedReferences) == 0) {
			written = append(written, presetID)
		}
	}
	for _, v := range r.PresetValues {
		preset, ok := id(v.RuntimeVariantPresetID)
		if !ok {
			continue
		}
		written = append(written, preset)
	}
	variant, named := id(r.RuntimeVariantID)
	if !named {
		return ""
	}
	for _, preset := range written {
		if f.presets[preset].RuntimeVariantID.UUID() != variant {
			return "a runtime variant preset of presetValues or of an input does not exist or belongs to another runtime variant"
		}
	}
	return ""
}

// writtenVariant is the runtime variant of the revision, false where the configuration has a
// deleted reference or writes no variant there is.
func (f suggestFacts) writtenVariant(r *recipe.ModelRevision, effective recipe.Effective) (sqlgen.ListSuggestionRuntimeVariantsRow, bool) {
	var none sqlgen.ListSuggestionRuntimeVariantsRow
	if r.RuntimeVariantID == nil || len(effective.DeletedReferences) > 0 {
		return none, false
	}
	id, ok := r.RuntimeVariantID.ID()
	if !ok {
		return none, false
	}
	variant, found := f.variants[id]
	return variant, found
}

// emptyInputValue stands for the value of an input a start has to give: a flag argument takes it
// as off, another argument as a value.
const emptyInputValue = "false"

// modelServing is what the create of a model deployment takes from the model definition
// (deployment.ServeModel), or why it refuses it. It is nil where that is not judged: a
// configuration with a deleted reference or no runtime variant, and a runtime variant that reads
// the model definition file of the model folder, which a suggestion does not read.
func (f suggestFacts) modelServing(r *recipe.ModelRevision, effective recipe.Effective) (*deployment.ModelServing, string) {
	variant, found := f.writtenVariant(r, effective)
	if !found || variant.ReadsVfolderConfigFiles {
		return nil, ""
	}
	values := map[uuid.UUID]string{}
	for _, v := range r.PresetValues {
		if v.RuntimeVariantPresetID == nil || v.Value == nil {
			continue
		}
		if preset, ok := v.RuntimeVariantPresetID.ID(); ok {
			values[preset] = *v.Value
		}
	}
	for _, in := range f.inputs {
		ref := in.Target.RuntimeVariantPresetID
		if ref == nil || !slices.Contains(effective.EmptyInputs, in.Name) {
			continue
		}
		if preset, ok := ref.ID(); ok {
			if _, written := values[preset]; !written {
				values[preset] = emptyInputValue
			}
		}
	}
	src := deployment.ModelSources{
		ServedName: uuid.Nil.String(), VariantName: variant.Name, Environ: json.RawMessage(r.Environ),
		Definitions: []json.RawMessage{variant.DefaultModelDefinition},
	}
	if request := (deployment.RevisionInput{ModelDefinition: json.RawMessage(r.ModelDefinition)}); request.HasModelDefinition() {
		src.Definitions = append(src.Definitions, request.ModelDefinition)
	}
	if m := r.ModelMountConfig; m != nil {
		src.Destination = m.MountDestination
	}
	for preset, value := range values {
		if p, ok := f.presets[preset]; ok {
			src.Values = append(src.Values, deployment.PresetValue{
				RuntimeVariantPresetID: new(entity.NewID[entity.RuntimeVariantPresetKind](preset)),
				PresetTarget:           p.PresetTarget, ValueType: p.ValueType, Key: p.Key, Value: value,
			})
		}
	}
	if variant.MetricsPort.Valid {
		src.Metrics = &deployment.MetricsEndpoint{Port: variant.MetricsPort.Int32, Path: variant.MetricsPath.String}
	}
	serving, err := deployment.ServeModel(errcode.Create, src)
	if err != nil {
		return nil, errcode.Reason(err)
	}
	return &serving, ""
}
