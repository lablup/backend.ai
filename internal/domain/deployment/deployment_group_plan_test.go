package deployment_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
)

func targetNames(g deployment.GroupFact, phase string) []string {
	var out []string
	for _, c := range g.Targets(phase) {
		out = append(out, c.Name)
	}
	return out
}

func TestGroupFactTargets(t *testing.T) {
	db, api := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	component := func(id uuid.UUID, name string, state deployment.DeploymentGroupComponentState) deployment.ComponentFact {
		return deployment.ComponentFact{ID: id, Name: name, State: state}
	}
	group := func(state deployment.DeploymentGroupState, desired deployment.DesiredState, a, b deployment.ComponentFact) deployment.GroupFact {
		b.DependsOn = []uuid.UUID{a.ID}
		return deployment.GroupFact{State: state, Desired: desired, Components: []deployment.ComponentFact{a, b}}
	}
	made := component(db, "db", deployment.ComponentCreated)
	made.Live, made.Ready = true, true
	late := component(db, "db", deployment.ComponentCreated)
	late.Live, late.Overdue = true, true
	waiting := component(api, "api", deployment.ComponentWaiting)
	dependent := component(api, "api", deployment.ComponentCreated)
	dependent.Live = true
	wasReady := late
	wasReady.WasReady = true

	for name, c := range map[string]struct {
		group deployment.GroupFact
		phase string
		want  []string
	}{
		"a component waits for its dependency": {
			group(deployment.DeploymentGroupCreating, deployment.DesiredReady, late, waiting), deployment.PhaseCreateComponents, nil},
		"a component whose dependency is ready is made": {
			group(deployment.DeploymentGroupCreating, deployment.DesiredReady, made, waiting), deployment.PhaseCreateComponents, []string{"api"}},
		"nothing is made once the termination is requested": {
			group(deployment.DeploymentGroupCreating, deployment.DesiredTerminated, made, waiting), deployment.PhaseCreateComponents, nil},
		"a late component of a creating group fails it": {
			group(deployment.DeploymentGroupCreating, deployment.DesiredReady, late, waiting), deployment.PhaseFailGroupCreating, []string{"db"}},
		"a ready group fails a late component never ready": {
			group(deployment.DeploymentGroupReady, deployment.DesiredReady, late, waiting), deployment.PhaseFailComponents, []string{"db"}},
		"a ready group keeps one that was ready": {
			group(deployment.DeploymentGroupReady, deployment.DesiredReady, wasReady, waiting), deployment.PhaseFailComponents, nil},
		"a creating group keeps one that was ready": {
			group(deployment.DeploymentGroupCreating, deployment.DesiredReady, wasReady, waiting), deployment.PhaseFailGroupCreating, nil},
		"the dependents end first": {
			group(deployment.DeploymentGroupTerminating, deployment.DesiredTerminated, made, dependent), deployment.PhaseEndComponents, []string{"api"}},
		"a dependency ends after its dependents": {
			group(deployment.DeploymentGroupTerminating, deployment.DesiredTerminated, made, waiting), deployment.PhaseEndComponents, []string{"db"}},
	} {
		if got := targetNames(c.group, c.phase); !slices.Equal(got, c.want) {
			t.Errorf("%s: targets = %v, want %v", name, got, c.want)
		}
	}
}

func TestGroupFactDue(t *testing.T) {
	ready := deployment.ComponentFact{State: deployment.ComponentCreated, Ready: true, Live: true}
	removed := deployment.ComponentFact{State: deployment.ComponentTerminating}
	lost := deployment.ComponentFact{State: deployment.ComponentCreated, WasReady: true, Live: true}
	unmade := deployment.ComponentFact{State: deployment.ComponentWaiting}
	group := func(state deployment.DeploymentGroupState, c ...deployment.ComponentFact) deployment.GroupFact {
		return deployment.GroupFact{State: state, Desired: deployment.DesiredReady, Components: c}
	}
	for name, c := range map[string]struct {
		group deployment.GroupFact
		phase string
		want  bool
	}{
		"every component is ready":                        {group(deployment.DeploymentGroupCreating, ready, removed), deployment.PhaseFinishGroupCreating, true},
		"one that was ready does not hold the group back": {group(deployment.DeploymentGroupCreating, ready, lost), deployment.PhaseFinishGroupCreating, true},
		"one not made holds it back":                      {group(deployment.DeploymentGroupCreating, lost, unmade), deployment.PhaseFinishGroupCreating, false},
		"a group with no component is ready":              {group(deployment.DeploymentGroupCreating), deployment.PhaseFinishGroupCreating, true},
		"a removed component keeps it terminating":        {group(deployment.DeploymentGroupTerminating, removed), deployment.PhaseFinishTerminating, false},
		"a live deployment keeps it terminating":          {group(deployment.DeploymentGroupTerminating, ready), deployment.PhaseFinishTerminating, false},
	} {
		if got := c.group.Due(c.phase); got != c.want {
			t.Errorf("%s: due = %v", name, got)
		}
	}
}

func TestGroupFactDueIsFalseWithinTheBackoff(t *testing.T) {
	g := deployment.GroupFact{State: deployment.DeploymentGroupCreating, Desired: deployment.DesiredTerminated}
	for _, phase := range []string{deployment.PhaseBeginTerminating, deployment.PhaseFinishTerminating, deployment.PhaseFinishGroupCreating,
		deployment.PhaseFailGroupCreating, deployment.PhaseCreateComponents, deployment.PhaseMarkReady, deployment.PhaseFailComponents,
		deployment.PhaseEndComponents} {
		g.BackedOff = true
		if g.Due(phase) {
			t.Errorf("%s is due within the backoff", phase)
		}
	}
}
