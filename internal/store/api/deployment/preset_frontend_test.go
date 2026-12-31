package deploymentstore_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

// listedPreset inserts a preset of the variant and the image of in, with the list, nil not
// specified, and names it in in.
func (e *env) listedPreset(t *testing.T, in *deployment.CreateInput, list []deployment.ComponentFrontend) {
	t.Helper()
	id := e.scan(t, `INSERT INTO deployment_revision_presets (runtime_variant_id, name, rank, image_id, resource_opts, ingress_frontends_specified)
		VALUES ($1, $2, 1, $3, '{}', $4) RETURNING id`, e.variant, "preset"+suffix(), in.Revision.ImageID.UUID(), list != nil)
	for i, f := range list {
		e.exec(t, `INSERT INTO deployment_revision_preset_ingress_frontends
			(deployment_revision_preset_id, position, target_port, ingress_gateway_group_id) VALUES ($1, $2, $3, $4)`,
			id, i+1, f.TargetPort, f.GroupID.UUID())
	}
	preset := entity.NewID[entity.DeploymentPresetKind](id)
	in.Revision.PresetID = &preset
}

func (e *env) defaultGroupOf(t *testing.T, purpose string) ingressgatewaygroupentity.IngressGatewayGroupID {
	t.Helper()
	return e.world().Frontend(t, purpose, 8000).GroupID
}

// A deployment has the frontends its preset lists; openToPublic of the request takes their
// place.
func TestCreateMakesTheFrontendsOfThePreset(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	chosen, closed := int32(8000), false
	for _, c := range []struct {
		name string
		list []deployment.ComponentFrontend
		open *bool
		want string
	}{
		{name: "not-specified", want: "authenticated:first"},
		{name: "none", list: []deployment.ComponentFrontend{}},
		{name: "public", list: []deployment.ComponentFrontend{{GroupID: public}}, want: "public:first"},
		{name: "public-port", list: []deployment.ComponentFrontend{{GroupID: public, TargetPort: &chosen}}, want: "public:8000"},
		{name: "request-wins", list: []deployment.ComponentFrontend{{GroupID: public}}, open: &closed, want: "authenticated:first"},
		{name: "request-wins-over-none", list: []deployment.ComponentFrontend{}, open: &closed, want: "authenticated:first"},
	} {
		in := e.modelInput(t)
		in.Name, in.OpenToPublic = c.name, c.open
		e.listedPreset(t, &in, c.list)
		d := e.createModel(t, in)
		if got := e.frontends(t, d.ID); got != c.want {
			t.Errorf("%s: frontends = %q, want %q", c.name, got, c.want)
		}
	}
}

// A preset with a group the domain and the project do not both allow, a purged one included,
// or a port the revision does not have is refused, naming the preset.
func TestCreateRefusesTheFrontendOfAPreset(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	missing := entity.NewID[ingressgatewaygroupentity.Kind](uuid.Must(uuid.NewV7()))
	absent := int32(9999)
	for name, item := range map[string]deployment.ComponentFrontend{
		"not-allowed": {GroupID: e.ingressGatewayGroup(t, "public", false)},
		"purged":      {GroupID: missing},
		"no-port":     {GroupID: public, TargetPort: &absent},
	} {
		in := e.modelInput(t)
		in.Name = name
		e.listedPreset(t, &in, []deployment.ComponentFrontend{item})
		_, err := e.store.CreateModel(e.admin, in, noFile())
		var ec *errcode.Error
		var fields entityext.FieldErrors
		if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput || !errors.As(err, &fields) ||
			fields[0].Path != "initial_revision.revision_preset_id" {
			t.Errorf("%s: fields = %+v, %v", name, fields, err)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM deployments`); n != 0 {
		t.Fatalf("%d deployments are left", n)
	}
}

// A component with no list is stored with the list of its preset, and with none when the preset
// specifies none.
func TestAComponentIsStoredWithTheListOfItsPreset(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	port := int32(8000)
	lists := map[string][]deployment.ComponentFrontend{
		"listed":        {{GroupID: public}, {GroupID: e.ingressGatewayGroup(t, "authenticated", true), TargetPort: &port}},
		"none":          {},
		"not-specified": nil,
	}
	var components []deployment.DeploymentGroupComponentInput
	var files []string
	for name, list := range lists {
		c := e.world().ModelComponent(t, name)
		e.listedPreset(t, &c.Create, list)
		components, files = append(components, c), append(files, name)
	}
	group := e.createGroup(t, e.groupOf(t, "svc", components...), modelFiles(files...))
	for name, want := range lists {
		if got := e.spec(t, group.ID, name).Deployment.Frontends; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: frontends = %#v, want %#v", name, got, want)
		}
	}
}
