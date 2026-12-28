package recipestore

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/recipe"
)

// createRefusal is why the create of a deployment or a model deployment rejects the values of the
// settings together, empty when it takes them and for a session. A recipe keeps such values, as
// the request of a start may write the ones that are missing or do not fit: the settings of a
// start hold them.
func (f suggestFacts) createRefusal(effective recipe.Effective) string {
	settings := effective.Settings
	var values recipe.DeploymentValues
	var ports []deployment.Port
	switch s := settings.(type) {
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
		if r := s.InitialRevision; r != nil {
			if why := f.presetRefusal(r, effective); why != "" {
				return why
			}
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
	// The ports of a model deployment are in its model definition, which is not read here.
	if _, general := settings.(*recipe.DeploymentSettings); general {
		route := deployment.RouteSettings{Port: values.RoutePort}
		if err := deployment.CheckRouteRequest(errcode.Create, route, []deployment.RevisionPorts{{Ports: ports}}); err != nil {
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
// each is of the runtime variant, and each preset value has a value or an input that fills it.
// A variant the request still has to give is not judged.
func (f suggestFacts) presetRefusal(r *recipe.ModelRevision, effective recipe.Effective) string {
	id := func(ref *recipe.Reference) (uuid.UUID, bool) {
		if ref == nil {
			return uuid.Nil, false
		}
		return ref.ID()
	}
	filled := map[uuid.UUID]bool{}
	// The presets the start writes a value for: those of presetValues and of the inputs to give.
	var written []uuid.UUID
	for _, in := range f.inputs {
		preset := in.Target.RuntimeVariantPresetID
		if preset == nil {
			continue
		}
		presetID, ok := preset.ID()
		filled[presetID] = ok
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
		if v.Value == nil && !filled[preset] {
			return "a preset value of presetValues has no value and no input gives it"
		}
		written = append(written, preset)
	}
	variant, named := id(r.RuntimeVariantID)
	if !named {
		return ""
	}
	for _, preset := range written {
		if f.presetVariants[preset] != variant {
			return "a runtime variant preset of presetValues or of an input does not exist or belongs to another runtime variant"
		}
	}
	return ""
}
