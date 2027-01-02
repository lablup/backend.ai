package deployment

import (
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/deploymentgroup"
)

// HealthStateHealthy is the observed_state of the health_check object of a replica that
// passes its health check.
const HealthStateHealthy = "healthy"

// The phases of the Steps and the Actions of a deployment group, besides PhaseBeginTerminating
// and PhaseFinishTerminating.
const (
	PhaseFinishGroupCreating = "finish_creating"
	PhaseFailGroupCreating   = "fail_creating"
	PhaseCreateComponents    = "create_components"
	PhaseMarkReady           = "mark_ready"
	PhaseFailComponents      = "fail_components"
	PhaseEndComponents       = "end_components"
)

// The failure codes of a component whose deployment was not made: its values or targets were
// refused, or the creation ended in an error.
const (
	CodeComponentRejected = "component_rejected"
	CodeComponentError    = "component_error"
)

// ComponentFact is what the worker reads of a component.
type ComponentFact struct {
	ID           uuid.UUID                     `json:"id"`
	Name         string                        `json:"name"`
	State        DeploymentGroupComponentState `json:"state"`
	DeploymentID entity.DeploymentID           `json:"deployment_id"`
	// DependsOn are the ids of the components it depends on.
	DependsOn []uuid.UUID `json:"depends_on"`
	// Ready is whether the component is ready now, and WasReady whether it was recorded as
	// ready.
	Ready    bool `json:"ready"`
	WasReady bool `json:"was_ready"`
	// Overdue is whether the dependency timeout passed.
	Overdue bool `json:"overdue"`
	// Live is whether the deployment exists and is not terminated, and Ending whether its
	// termination is requested.
	Live   bool `json:"live"`
	Ending bool `json:"ending"`
}

// GroupFact is what the worker reads of a group.
type GroupFact struct {
	ID      deploymentgroup.DeploymentGroupID
	State   DeploymentGroupState
	Desired DesiredState
	// BackedOff is whether the phase the facts were read for failed within its backoff.
	BackedOff  bool
	Components []ComponentFact
}

// GroupQuery names a phase of the groups in one state and, for the candidates, what to leave
// out.
type GroupQuery struct {
	Phase string
	From  DeploymentGroupState
	Scan  Scan[deploymentgroup.Kind]
}

// ComponentsCreated are the groups that got a component and those of which one was not made.
type ComponentsCreated struct {
	Done   []deploymentgroup.DeploymentGroupID
	Failed []deploymentgroup.DeploymentGroupID
}

// Due reports whether phase has work on the group.
func (g GroupFact) Due(phase string) bool {
	if g.BackedOff {
		return false
	}
	switch phase {
	case PhaseBeginTerminating:
		return g.Desired == DesiredTerminated && g.State != DeploymentGroupTerminating && g.State != DeploymentGroupTerminated
	case PhaseFinishGroupCreating:
		return g.State == DeploymentGroupCreating && g.Desired == DesiredReady && !slices.ContainsFunc(g.Components, func(c ComponentFact) bool {
			return c.wanted() && !c.Ready && !c.settled()
		})
	case PhaseFinishTerminating:
		return g.State == DeploymentGroupTerminating && !slices.ContainsFunc(g.Components, func(c ComponentFact) bool {
			return c.Live || c.State == ComponentTerminating
		})
	default:
		return len(g.Targets(phase)) > 0
	}
}

// Targets returns the components phase acts on:
//
//   - create_components: waiting ones whose dependencies are all ready.
//   - mark_ready: ready ones not yet recorded as ready.
//   - fail_creating, fail_components: ones of a creating or a ready group that were never
//     ready and are not ready after the timeout.
//   - end_components: ones being removed, and in a terminating group those no live component
//     depends on.
func (g GroupFact) Targets(phase string) []ComponentFact {
	active := g.Desired == DesiredReady && (g.State == DeploymentGroupCreating || g.State == DeploymentGroupReady)
	var keep func(ComponentFact) bool
	switch phase {
	case PhaseCreateComponents:
		keep = func(c ComponentFact) bool { return active && c.State == ComponentWaiting && g.dependenciesReady(c) }
	case PhaseMarkReady:
		keep = func(c ComponentFact) bool {
			return active && c.State == ComponentCreated && c.Ready && !c.WasReady
		}
	case PhaseFailGroupCreating:
		keep = func(c ComponentFact) bool {
			return active && g.State == DeploymentGroupCreating && c.late()
		}
	case PhaseFailComponents:
		keep = func(c ComponentFact) bool {
			return active && g.State == DeploymentGroupReady && c.late()
		}
	case PhaseEndComponents:
		keep = g.endable
	default:
		return nil
	}
	var out []ComponentFact
	for _, c := range g.Components {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

// wanted reports a component the group still wants.
func (c ComponentFact) wanted() bool {
	return c.State != ComponentTerminating && c.State != ComponentTerminated
}

// settled reports a component that was made and was ready, whether or not it is now: the group
// does not wait for it to become ready.
func (c ComponentFact) settled() bool { return c.State == ComponentCreated && c.WasReady }

// late reports a component that was never ready, is not ready after the timeout and is not
// marked failed.
func (c ComponentFact) late() bool {
	return (c.State == ComponentWaiting || c.State == ComponentCreated) && !c.Ready && !c.WasReady && c.Overdue
}

func (g GroupFact) dependenciesReady(c ComponentFact) bool {
	return !slices.ContainsFunc(c.DependsOn, func(id uuid.UUID) bool {
		return !slices.ContainsFunc(g.Components, func(d ComponentFact) bool {
			return d.ID == id && d.State == ComponentCreated && d.Ready
		})
	})
}

// endable reports a component with something to do to end it: a removed one until it is
// deleted, and one of a terminating group whose dependents have no live deployment.
func (g GroupFact) endable(c ComponentFact) bool {
	switch {
	case g.State == DeploymentGroupTerminated:
		return false
	case c.State == ComponentTerminating:
		return !c.Live || !c.Ending
	case g.State != DeploymentGroupTerminating || !c.Live || c.Ending:
		return false
	}
	return !slices.ContainsFunc(g.Components, func(d ComponentFact) bool {
		return d.Live && slices.Contains(d.DependsOn, c.ID)
	})
}

// ComponentEnvironNames are the names of the variables a component gets for the one named
// name: its URL and its access token.
func ComponentEnvironNames(name string) (url, token string) {
	prefix := ComponentEnvironPrefix + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
	return prefix + "_URL", prefix + "_TOKEN"
}

// MissingComponents returns those of the components of names whose variables environ lacks.
func MissingComponents(names []string, environ map[string]string) []string {
	var out []string
	for _, name := range names {
		url, _ := ComponentEnvironNames(name)
		if _, ok := environ[url]; !ok {
			out = append(out, name)
		}
	}
	return out
}
