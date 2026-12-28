package recipestore

import (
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
func (f suggestFacts) createRefusal(settings recipe.Settings) string {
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
			if why := f.presetRefusal(r); why != "" {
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

// presetRefusal checks that each runtime variant preset is of the runtime variant. A variant the
// request still has to give is not judged.
func (f suggestFacts) presetRefusal(r *recipe.ModelRevision) string {
	id := func(ref *recipe.Reference) (uuid.UUID, bool) {
		if ref == nil {
			return uuid.Nil, false
		}
		return ref.ID()
	}
	variant, named := id(r.RuntimeVariantID)
	if !named {
		return ""
	}
	for _, v := range r.PresetValues {
		if preset, ok := id(v.RuntimeVariantPresetID); ok && f.presetVariants[preset] != variant {
			return "a runtime variant preset of presetValues does not exist or belongs to another runtime variant"
		}
	}
	return ""
}
