package deployment_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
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

// A component of the kind deployment names no model, at the creation and at the add.
func TestDeploymentGroupDeploymentComponentNamesNoModel(t *testing.T) {
	variant := entity.NewID[entity.RuntimeVariantKind](uuid.Nil)
	preset := entity.NewID[entity.DeploymentPresetKind](uuid.Nil)
	for name, set := range map[string]func(*deployment.RevisionInput){
		"a runtime variant":  func(r *deployment.RevisionInput) { r.RuntimeVariantID = &variant },
		"a preset":           func(r *deployment.RevisionInput) { r.PresetID = &preset },
		"a model folder":     func(r *deployment.RevisionInput) { r.ModelMount = &deployment.ModelMountInput{} },
		"a model definition": func(r *deployment.RevisionInput) { r.ModelDefinition = json.RawMessage(`{}`) },
		"a preset value":     func(r *deployment.RevisionInput) { r.PresetValues = []deployment.PresetValueInput{{Value: "1"}} },
	} {
		t.Run(name, func(t *testing.T) {
			c := component("a")
			set(&c.Create.Revision)
			create := groupInput(c)
			add := deployment.AddDeploymentGroupComponentInput{Component: create.Components[0]}
			for op, err := range map[string]error{"create": create.Validate(), "add": add.Validate()} {
				if kind, _ := errcode.KindOf(err); kind != errcode.InvalidInput || !strings.Contains(err.Error(), "model_deployment") {
					t.Errorf("%s: err = %v, want invalid input that names model_deployment", op, err)
				}
			}
		})
	}
}

func TestCheckDependencyRevisions(t *testing.T) {
	ported := deployment.RevisionPorts{Ports: []deployment.Port{{Port: 8000, Protocol: deployment.PortHTTP}}}
	bare := deployment.RevisionPorts{}
	// A model revision whose ports are not filled yet is taken, as the route rules take it.
	pending := deployment.RevisionPorts{NamesModel: true}
	for name, c := range map[string]struct {
		serving []deployment.RevisionPorts
		ok      bool
	}{
		"ports":                  {[]deployment.RevisionPorts{ported}, true},
		"ports not filled":       {[]deployment.RevisionPorts{pending}, true},
		"no port":                {[]deployment.RevisionPorts{bare}, false},
		"one revision with none": {[]deployment.RevisionPorts{ported, bare}, false},
		"no active revision":     {nil, false},
	} {
		if err := deployment.CheckDependencyRevisions(errcode.Update, "a", c.serving); (err == nil) != c.ok {
			t.Errorf("%s: err = %v", name, err)
		}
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

// A component says its addresses with ingressFrontends alone, each a port and an ingress
// gateway group named once, with no name and no port of the address.
func TestDeploymentGroupComponentAddresses(t *testing.T) {
	group := ingressgatewaygroup.IngressGatewayGroupID{}
	item := deployment.FrontendInput{GroupID: group, TargetPort: 8000}
	open, routePort, name, port := true, int32(8000), "web", 443
	for what, c := range map[string]struct {
		set func(*deployment.CreateInput)
		ok  bool
	}{
		"not specified": {func(*deployment.CreateInput) {}, true},
		"an empty list": {func(in *deployment.CreateInput) { in.Frontends = []deployment.FrontendInput{} }, true},
		"one item":      {func(in *deployment.CreateInput) { in.Frontends = []deployment.FrontendInput{item} }, true},
		"an item twice": {func(in *deployment.CreateInput) { in.Frontends = []deployment.FrontendInput{item, item} }, false},
		"openToPublic":  {func(in *deployment.CreateInput) { in.OpenToPublic = &open }, false},
		"routePort":     {func(in *deployment.CreateInput) { in.RoutePort = &routePort }, false},
		"a name": {func(in *deployment.CreateInput) {
			in.Frontends = []deployment.FrontendInput{{TargetPort: 8000, Subdomain: &name}}
		}, false},
		"an address port": {func(in *deployment.CreateInput) {
			in.Frontends = []deployment.FrontendInput{{TargetPort: 8000, Port: &port}}
		}, false},
		"an enforcement": {func(in *deployment.CreateInput) {
			in.Frontends = []deployment.FrontendInput{{TargetPort: 8000, Enforcement: deployment.PortPreferred}}
		}, false},
		"a port of 0": {func(in *deployment.CreateInput) { in.Frontends = []deployment.FrontendInput{{}} }, false},
	} {
		web := component("web")
		c.set(&web.Create)
		err := groupInput(web).Validate()
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v", what, err)
		}
	}
}

// A refusal of an address of a component names the component in the field path: by its index
// in a create, and as the component of an add.
func TestDeploymentGroupComponentAddressPaths(t *testing.T) {
	item := deployment.FrontendInput{TargetPort: 8000}
	open, routePort, name, port := true, int32(8000), "web", 443
	list := func(items ...deployment.FrontendInput) func(*deployment.CreateInput) {
		return func(in *deployment.CreateInput) { in.Frontends = items }
	}
	for path, set := range map[string]func(*deployment.CreateInput){
		"open_to_public":                   func(in *deployment.CreateInput) { in.OpenToPublic = &open },
		"route_port":                       func(in *deployment.CreateInput) { in.RoutePort = &routePort },
		"ingress_frontends[0].subdomain":   list(deployment.FrontendInput{TargetPort: 8000, Subdomain: &name}),
		"ingress_frontends[0].port":        list(deployment.FrontendInput{TargetPort: 8000, Port: &port}),
		"ingress_frontends[0].enforcement": list(deployment.FrontendInput{TargetPort: 8000, Enforcement: deployment.PortStrict}),
		"ingress_frontends[1].target_port": list(item, deployment.FrontendInput{}),
		"ingress_frontends[1]":             list(item, item),
	} {
		web := component("web")
		set(&web.Create)
		var fields entityext.FieldErrors
		err := groupInput(component("db"), web).Validate()
		if !errors.As(err, &fields) || len(fields) != 1 || fields[0].Path != "components[1]."+path {
			t.Errorf("%s: fields of a create = %+v, %v", path, fields, err)
		}
		fields = nil
		err = deployment.AddDeploymentGroupComponentInput{Component: web}.Validate()
		if !errors.As(err, &fields) || len(fields) != 1 || fields[0].Path != "component."+path {
			t.Errorf("%s: fields of an add = %+v, %v", path, fields, err)
		}
	}
}
