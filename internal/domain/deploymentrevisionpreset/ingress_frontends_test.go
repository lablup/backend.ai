package deploymentrevisionpreset_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/deploymentrevisionpreset"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/patch"
)

// The ingress frontends of a preset are at most 100, with a port of 1 to 65535 or none, and each
// port and group once.
func TestTheIngressFrontendsOfAPresetAreChecked(t *testing.T) {
	group := entity.NewID[ingressgatewaygroupentity.Kind](uuid.Must(uuid.NewV7()))
	port := func(p int32) deploymentrevisionpreset.IngressFrontend {
		return deploymentrevisionpreset.IngressFrontend{GroupID: group, TargetPort: &p}
	}
	first := deploymentrevisionpreset.IngressFrontend{GroupID: group}
	for name, c := range map[string]struct {
		list  []deploymentrevisionpreset.IngressFrontend
		field string
	}{
		"not specified": {},
		"none":          {list: []deploymentrevisionpreset.IngressFrontend{}},
		"ports":         {list: []deploymentrevisionpreset.IngressFrontend{first, port(8000), port(65535)}},
		"port 0":        {list: []deploymentrevisionpreset.IngressFrontend{port(0)}, field: "deployment_defaults.ingress_frontends[0].target_port"},
		"port 65536":    {list: []deploymentrevisionpreset.IngressFrontend{first, port(65536)}, field: "deployment_defaults.ingress_frontends[1].target_port"},
		"named twice":   {list: []deploymentrevisionpreset.IngressFrontend{first, first}, field: "deployment_defaults.ingress_frontends[1]"},
		"too many":      {list: slices.Repeat([]deploymentrevisionpreset.IngressFrontend{first}, deploymentrevisionpreset.MaxIngressFrontends+1), field: "-"},
	} {
		update := deploymentrevisionpreset.UpdateInput{}
		if c.list != nil {
			update.Defaults.IngressFrontends = patch.Set(c.list)
		}
		for of, err := range map[string]error{
			"create": deploymentrevisionpreset.CreateInput{
				Name: "p", Defaults: deploymentrevisionpreset.DefaultsInput{IngressFrontends: c.list}}.Validate(),
			"update": update.Validate(),
		} {
			if c.field == "" {
				if err != nil {
					t.Errorf("%s %s: %v", name, of, err)
				}
				continue
			}
			if !errors.Is(err, errcode.InvalidInput) {
				t.Errorf("%s %s: err = %v, want invalid input", name, of, err)
			}
			var fields entityext.FieldErrors
			if c.field != "-" && (!errors.As(err, &fields) || fields[0].Path != c.field) {
				t.Errorf("%s %s: fields = %+v", name, of, fields)
			}
		}
	}
}
