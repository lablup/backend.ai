package deploymentstore_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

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
		if public := strings.HasPrefix(c.want, "public:"); d.OpenToPublic != public {
			t.Errorf("%s: openToPublic = %t, want %t", c.name, d.OpenToPublic, public)
		}
		if got := e.frontends(t, d.ID); got != c.want {
			t.Errorf("%s: frontends = %q, want %q", c.name, got, c.want)
		}
	}
}

// A preset with a group the domain and the project do not both allow or a port the revision
// does not have is refused, naming the preset.
func TestCreateRefusesTheFrontendOfAPreset(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	absent := int32(9999)
	for name, item := range map[string]deployment.ComponentFrontend{
		"not-allowed": {GroupID: e.ingressGatewayGroup(t, "public", false)},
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

// An item with no target port is on the route port, else on the first port, so a preset that
// also names that port in the same group is refused; another port is made beside it.
func TestCreateRefusesAPresetThatNamesOneAddressTwice(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	first, second := int32(8000), int32(9000)
	const twoPorts = `UPDATE runtime_variants SET default_model_definition = '{"models":[
		{"name":"m","model_path":"/models","service":{"port":8000,"start_command":"serve"}},
		{"name":"n","model_path":"/models","service":{"port":9000,"start_command":"serve"}}]}' WHERE id = $1`
	for _, c := range []struct {
		name      string
		routePort *int32
		explicit  int32
		want      string
	}{
		{name: "first-twice", explicit: first},
		{name: "first-and-another", explicit: second, want: "public:9000,public:first"},
		{name: "route-port-twice", routePort: &second, explicit: second},
		{name: "route-port-and-first", routePort: &second, explicit: first, want: "public:8000,public:9000"},
	} {
		in := e.modelInput(t)
		e.exec(t, twoPorts, e.variant)
		in.Name, in.RoutePort = c.name, c.routePort
		e.listedPreset(t, &in, []deployment.ComponentFrontend{{GroupID: public}, {GroupID: public, TargetPort: &c.explicit}})
		m, err := e.store.CreateModel(e.admin, in, noFile())
		if c.want == "" {
			wantPresetRefusal(t, c.name, err)
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := strings.Split(e.frontends(t, entity.NewID[entity.DeploymentKind](m.ID.UUID())), ",")
		slices.Sort(got)
		if joined := strings.Join(got, ","); joined != c.want {
			t.Errorf("%s: frontends = %q, want %q", c.name, joined, c.want)
		}
	}
}

// A preset with an item on the first port by no number and one by its number is refused whatever
// the groups, naming the preset, or the recipe for the list of a recipe; a second request is
// refused the same and nothing is left.
func TestCreateRefusesTheFirstPortWithAndWithoutItsNumber(t *testing.T) {
	e := newEnv(t)
	public, authenticated := e.defaultGroupOf(t, "public"), e.defaultGroupOf(t, "authenticated")
	port := int32(8000)
	list := []deployment.ComponentFrontend{{GroupID: public}, {GroupID: authenticated, TargetPort: &port}}
	preset := e.modelInput(t)
	e.listedPreset(t, &preset, list)
	recipe := e.modelInput(t)
	recipe.Name, recipe.RecipeFrontends = "of-a-recipe", list
	for field, in := range map[string]deployment.CreateInput{"initial_revision.revision_preset_id": preset, "recipe": recipe} {
		for range 2 {
			_, err := e.store.CreateModel(e.admin, in, noFile())
			var ec *errcode.Error
			var fields entityext.FieldErrors
			if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput || !errors.As(err, &fields) || fields[0].Path != field {
				t.Errorf("%s: fields = %+v, %v", field, fields, err)
			}
		}
	}
	c := e.world().ModelComponent(t, "model")
	e.listedPreset(t, &c.Create, list)
	_, err := e.store.CreateDeploymentGroup(e.admin, e.groupOf(t, "svc", c), modelFiles("model"))
	wantPresetRefusal(t, "component", err)
	if n := e.count(t, `SELECT count(*) FROM deployments`) + e.groupRows(t); n != 0 {
		t.Fatalf("%d rows are left", n)
	}
}

// A component whose preset names its first port twice in one group is refused, naming the preset
// of the component.
func TestAComponentRefusesAPresetThatNamesOneAddressTwice(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	port := int32(8000)
	c := e.world().ModelComponent(t, "model")
	e.listedPreset(t, &c.Create, []deployment.ComponentFrontend{{GroupID: public}, {GroupID: public, TargetPort: &port}})
	_, err := e.store.CreateDeploymentGroup(e.admin, e.groupOf(t, "svc", c), modelFiles("model"))
	wantPresetRefusal(t, "component", err)
	if n := e.groupRows(t); n != 0 {
		t.Fatalf("%d rows are left", n)
	}
}

// A create waits for a write of its preset and reads the flag and the list that write leaves.
func TestCreateReadsThePresetAfterAWriteOfIt(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	in := e.modelInput(t)
	e.listedPreset(t, &in, []deployment.ComponentFrontend{{GroupID: public}})
	preset := in.Revision.PresetID.UUID()

	write, err := e.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	// Rollback after Commit does nothing.
	defer func() { _ = write.Rollback(t.Context()) }()
	for _, query := range []string{
		`SELECT 1 FROM deployment_revision_presets WHERE id = $1 FOR UPDATE`,
		`UPDATE deployment_revision_presets SET ingress_frontends_specified = false WHERE id = $1`,
		`DELETE FROM deployment_revision_preset_ingress_frontends WHERE deployment_revision_preset_id = $1`,
	} {
		if _, err := write.Exec(t.Context(), query, preset); err != nil {
			t.Fatal(err)
		}
	}

	var made deployment.ModelDeployment
	done := make(chan error, 1)
	go func() {
		var err error
		made, err = e.store.CreateModel(e.admin, in, noFile())
		done <- err
	}()
	e.waitForALock(t)
	if err := write.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := e.frontends(t, entity.NewID[entity.DeploymentKind](made.ID.UUID())); got != "authenticated:first" {
		t.Errorf("frontends = %q, want authenticated:first", got)
	}
}

func wantPresetRefusal(t *testing.T, name string, err error) {
	t.Helper()
	var ec *errcode.Error
	var fields entityext.FieldErrors
	if !errors.As(err, &ec) || ec.Kind != errcode.InvalidInput || !errors.As(err, &fields) ||
		!strings.HasSuffix(fields[0].Path, "initial_revision.revision_preset_id") {
		t.Errorf("%s: fields = %+v, %v", name, fields, err)
	}
}

// A component with no list is stored with the list of its preset, and with none when the preset
// specifies none.
func TestAComponentIsStoredWithTheListOfItsPreset(t *testing.T) {
	e := newEnv(t)
	public := e.defaultGroupOf(t, "public")
	port := int32(9100) // not the first port, which the list names with no port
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
