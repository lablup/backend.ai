package deploymentgroupsrest

import (
	"reflect"
	"strings"
	"testing"

	"github.com/lablup/backend.ai/internal/api/rest/deploymentgroups/gen"
	deploymentsgen "github.com/lablup/backend.ai/internal/api/rest/deployments/gen"
	modeldeploymentsgen "github.com/lablup/backend.ai/internal/api/rest/modeldeployments/gen"
)

// jsonFields are the JSON names of the fields of v, with those of the revision it holds.
func jsonFields(t reflect.Type, prefix string, out map[string]string) {
	for f := range t.Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		ft := f.Type
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice {
			ft = ft.Elem()
		}
		out[prefix+name] = ft.Kind().String()
		if ft.Kind() == reflect.Struct && ft.NumField() > 0 && ft.Field(0).IsExported() {
			jsonFields(ft, prefix+name+".", out)
		}
	}
}

// A component is converted through the body of the creation of its kind, which drops a field
// it does not name.
func TestAComponentHoldsFieldsOfTheCreationOfItsKind(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ component, create reflect.Type }{
		{reflect.TypeFor[gen.DeploymentGroupDeploymentInput](), reflect.TypeFor[deploymentsgen.CreateDeploymentInput]()},
		{reflect.TypeFor[gen.DeploymentGroupModelDeploymentInput](), reflect.TypeFor[modeldeploymentsgen.CreateModelDeploymentInput]()},
	} {
		component, create := map[string]string{}, map[string]string{}
		jsonFields(c.component, "", component)
		jsonFields(c.create, "", create)
		for name, kind := range component {
			if create[name] != kind {
				t.Errorf("%s: the field %q is %s, in the creation %q", c.component.Name(), name, kind, create[name])
			}
		}
	}
}
