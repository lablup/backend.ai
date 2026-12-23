package deployment_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func groupInput(components ...deployment.DeploymentGroupComponentInput) deployment.CreateDeploymentGroupInput {
	project := entity.NewID[entity.ProjectKind](uuid.Nil)
	for i := range components {
		if components[i].Create.ProjectID == (entity.ProjectID{}) {
			components[i].Create.ProjectID = project
		}
	}
	return deployment.CreateDeploymentGroupInput{ProjectID: project, Name: "svc", Components: components}
}

func component(name string, dependsOn ...string) deployment.DeploymentGroupComponentInput {
	image := entity.NewID[entity.ImageKind](uuid.Nil)
	return deployment.DeploymentGroupComponentInput{
		Name: name, Kind: deployment.ComponentDeployment, DependsOn: dependsOn,
		Create: deployment.CreateInput{Name: name, Revision: deployment.RevisionInput{ImageID: &image}},
	}
}

func TestCreateDeploymentGroupInputValidate(t *testing.T) {
	withEnviron := component("a")
	withEnviron.Create.Revision.Environ = json.RawMessage(`{"BACKENDAI_COMPONENT_B_URL":"x"}`)
	otherProject := component("a")
	otherProject.Create.ProjectID = entity.NewID[entity.ProjectKind](uuid.Must(uuid.NewV7()))
	badCreate := component("a")
	badCreate.Create.Name = " "
	badKind := component("a")
	badKind.Kind = "other"
	zero := int32(0)
	noTimeout := groupInput(component("a"))
	noTimeout.DependencyTimeoutSeconds = &zero
	noName := groupInput(component("a"))
	noName.Name = " "
	longName := groupInput(component("a"))
	longName.Name = strings.Repeat("x", deployment.MaxDeploymentGroupNameLength+1)

	for name, c := range map[string]struct {
		in deployment.CreateDeploymentGroupInput
		ok bool
	}{
		"a chain":                 {groupInput(component("a"), component("b", "a"), component("c", "a", "b")), true},
		"a cycle":                 {groupInput(component("a", "c"), component("b", "a"), component("c", "b")), false},
		"a self dependency":       {groupInput(component("a", "a")), false},
		"an unknown dependency":   {groupInput(component("a", "b")), false},
		"a dependency twice":      {groupInput(component("a"), component("b", "a", "a")), false},
		"a name twice":            {groupInput(component("a"), component("a")), false},
		"an upper case name":      {groupInput(component("Api")), false},
		"an underscore":           {groupInput(component("a_b")), false},
		"a long component name":   {groupInput(component(strings.Repeat("a", deployment.MaxDeploymentGroupComponentLength+1))), false},
		"no component":            {groupInput(), false},
		"a reserved environ name": {groupInput(withEnviron), false},
		"another project":         {groupInput(otherProject), false},
		"an invalid creation":     {groupInput(badCreate), false},
		"an unknown kind":         {groupInput(badKind), false},
		"a timeout of zero":       {noTimeout, false},
		"a blank name":            {noName, false},
		"a long name":             {longName, false},
	} {
		t.Run(name, func(t *testing.T) {
			err := c.in.Validate()
			if c.ok {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput {
				t.Fatalf("err = %v, want invalid input", err)
			}
		})
	}
}

func TestDeploymentGroupStates(t *testing.T) {
	for _, c := range []struct {
		state           deployment.DeploymentGroupState
		desired         deployment.DesiredState
		addable, remove bool
	}{
		{deployment.DeploymentGroupCreating, deployment.DesiredReady, false, true},
		{deployment.DeploymentGroupReady, deployment.DesiredReady, true, true},
		{deployment.DeploymentGroupReady, deployment.DesiredTerminated, false, false},
		{deployment.DeploymentGroupFailed, deployment.DesiredReady, false, false},
		{deployment.DeploymentGroupTerminating, deployment.DesiredTerminated, false, false},
		{deployment.DeploymentGroupTerminated, deployment.DesiredTerminated, false, false},
	} {
		if got := deployment.CheckComponentAddable(c.state, c.desired) == nil; got != c.addable {
			t.Errorf("addable(%s, %s) = %v", c.state, c.desired, got)
		}
		if got := deployment.CheckComponentRemovable(c.state, c.desired) == nil; got != c.remove {
			t.Errorf("removable(%s, %s) = %v", c.state, c.desired, got)
		}
		if got := deployment.CheckPurgeableDeploymentGroup(c.state) == nil; got != (c.state == deployment.DeploymentGroupTerminated) {
			t.Errorf("purgeable(%s) = %v", c.state, got)
		}
	}
}
