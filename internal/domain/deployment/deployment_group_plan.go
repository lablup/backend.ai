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

// CodeComponentRejected is the failure code of a component whose deployment was not made.
const CodeComponentRejected = "component_rejected"

// ComponentFact is what the worker reads of a component.
type ComponentFact struct {
	ID           uuid.UUID
	Name         string
	State        DeploymentGroupComponentState
	DeploymentID entity.DeploymentID
	// DependsOn are the ids of the components it depends on.
	DependsOn []uuid.UUID
	// Ready is whether the component is ready now, and WasReady whether it was recorded as
	// ready.
	Ready    bool
	WasReady bool
	// Overdue is whether the dependency timeout passed.
	Overdue bool
	// Live is whether the deployment exists and is not terminated, and Ending whether its
	// termination is requested.
	Live   bool
	Ending bool
}

// GroupFact is what the worker reads of a group.
type GroupFact struct {
	ID      deploymentgroup.DeploymentGroupID
	State   DeploymentGroupState
	Desired DesiredState
	// BackedOff is whether the creation of a component failed within its backoff.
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
	switch phase {
	case PhaseBeginTerminating:
		return g.Desired == DesiredTerminated && g.State != DeploymentGroupTerminating && g.State != DeploymentGroupTerminated
	case PhaseFinishGroupCreating:
		return g.State == DeploymentGroupCreating && g.Desired == DesiredReady && !slices.ContainsFunc(g.Components, func(c ComponentFact) bool {
			return c.wanted() && !c.Ready
		})
	case PhaseFinishTerminating:
		return g.State == DeploymentGroupTerminating && !slices.ContainsFunc(g.Components, func(c ComponentFact) bool {
			return c.Live || c.State == ComponentTerminating
		})
	case PhaseCreateComponents:
		return !g.BackedOff && len(g.Targets(phase)) > 0
	default:
		return len(g.Targets(phase)) > 0
	}
}

// Targets returns the components phase acts on:
//
//   - create_components: waiting ones whose dependencies are all ready.
//   - mark_ready: ready ones of a ready group not yet recorded as ready.
//   - fail_creating, fail_components: ones that are not ready after the timeout, in a creating
//     group every one and in a ready group those never ready.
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
			return active && g.State == DeploymentGroupReady && c.State == ComponentCreated && c.Ready && !c.WasReady
		}
	case PhaseFailGroupCreating:
		keep = func(c ComponentFact) bool {
			return active && g.State == DeploymentGroupCreating && c.late()
		}
	case PhaseFailComponents:
		keep = func(c ComponentFact) bool {
			return active && g.State == DeploymentGroupReady && c.late() && !c.WasReady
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

// late reports a component that is not ready after the timeout and is not marked failed.
func (c ComponentFact) late() bool {
	return (c.State == ComponentWaiting || c.State == ComponentCreated) && !c.Ready && c.Overdue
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
