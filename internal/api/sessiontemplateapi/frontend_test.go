package sessiontemplateapi_test

import (
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
)

func TestIngressFrontendInputRejectsOtherMembers(t *testing.T) {
	group := uuid.Must(uuid.NewV7())
	item := `"app_name":"web","ingress_gateway_group_id":"` + group.String() + `"`
	var got []sessiontemplateapi.IngressFrontendInput
	require.NoError(t, json.Unmarshal([]byte(`[{`+item+`}]`), &got))
	require.Equal(t, []sessiontemplateapi.IngressFrontendInput{{AppName: "web", IngressGatewayGroupID: group}}, got)

	for _, member := range []string{`"subdomain":"a"`, `"port":443`, `"port_enforcement":"strict"`, `"subdomain":null`, `"other":1`} {
		require.Error(t, json.Unmarshal([]byte(`[{`+item+`,`+member+`}]`), &got), member)
	}
}
