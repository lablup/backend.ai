package deployment_test

import (
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/domain/deployment"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewaygroupentity "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/entityext"
	"github.com/lablup/backend.ai/internal/domain/errcode"
)

func TestSettleRefusesTheFirstPortBothWithAndWithoutItsNumber(t *testing.T) {
	first, second := int32(8000), int32(9000)
	web := entity.NewID[ingressgatewaygroupentity.Kind](uuid.Must(uuid.NewV7()))
	vpn := entity.NewID[ingressgatewaygroupentity.Kind](uuid.Must(uuid.NewV7()))
	serving := []deployment.RevisionPorts{{Ports: []deployment.Port{
		{Port: first, Protocol: deployment.PortHTTP}, {Port: second, Protocol: deployment.PortHTTP},
	}}}
	on := func(group ingressgatewaygroupentity.IngressGatewayGroupID, port *int32) deployment.ComponentFrontend {
		return deployment.ComponentFrontend{GroupID: group, TargetPort: port}
	}
	cases := []struct {
		name    string
		items   []deployment.ComponentFrontend
		route   *int32
		serving []deployment.RevisionPorts
		refused bool
	}{
		{name: "another group", items: []deployment.ComponentFrontend{on(web, nil), on(vpn, &first)}, serving: serving, refused: true},
		{name: "number first", items: []deployment.ComponentFrontend{on(vpn, &first), on(web, nil)}, serving: serving, refused: true},
		{name: "another port", items: []deployment.ComponentFrontend{on(web, nil), on(vpn, &second)}, serving: serving},
		{name: "numbers alone", items: []deployment.ComponentFrontend{on(web, &first), on(vpn, &first)}, serving: serving},
		{name: "no number", items: []deployment.ComponentFrontend{on(web, nil), on(vpn, nil)}, serving: serving},
		{name: "a route port", items: []deployment.ComponentFrontend{on(web, nil), on(vpn, &first)}, route: &second, serving: serving},
		{name: "the first port as route port", items: []deployment.ComponentFrontend{on(web, nil), on(vpn, &first)}, route: &first, serving: serving},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			listed := deployment.ListedFrontends{
				Items: c.items, RoutePort: c.route, Serving: c.serving, Path: "recipe",
				Allowed: func(ingressgatewaygroupentity.IngressGatewayGroupID) error { return nil },
			}
			out, err := listed.Settle()
			if !c.refused {
				require.NoError(t, err)
				require.Len(t, out, len(c.items))
				return
			}
			var refusal *errcode.Error
			require.True(t, errors.As(err, &refusal), "%v", err)
			require.Equal(t, errcode.InvalidInput, refusal.Kind)
			var fields entityext.FieldErrors
			require.True(t, errors.As(err, &fields), "%v", err)
			require.Equal(t, "recipe", fields[0].Path)
		})
	}
}
