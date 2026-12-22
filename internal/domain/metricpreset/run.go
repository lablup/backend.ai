package metricpreset

import (
	"fmt"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// LabelDeployment is the label of the deployment on every series of a session metric.
const LabelDeployment = "backendai_deployment_id"

// Matcher is a condition `Name="Value"` the server adds to every series selector of a query.
type Matcher struct {
	Name  string
	Value string
}

// DeploymentMatchers are the conditions of the run of the preset for one deployment. Only a
// session preset serves a deployment.
func (p MetricPreset) DeploymentMatchers(id uuid.UUID) ([]Matcher, error) {
	if p.TargetType == nil {
		return nil, invalid(errcode.Read, "the preset has no target type, so it does not serve a deployment")
	}
	if *p.TargetType != TargetSession {
		return nil, invalid(errcode.Read, fmt.Sprintf("the preset reads a %s metric, so it does not serve a deployment", string(*p.TargetType)))
	}
	return []Matcher{{Name: LabelDeployment, Value: id.String()}}, nil
}
