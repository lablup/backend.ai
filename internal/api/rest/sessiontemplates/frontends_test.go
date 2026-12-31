package sessiontemplatesrest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/api/sessiontemplateapi"
	"github.com/lablup/backend.ai/internal/api/validate"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/sessiontemplate"
)

// savedOps keeps the inputs that reach a create and an update.
type savedOps struct {
	sessiontemplateapi.Ops
	created []sessiontemplate.CreateInput
	updated []sessiontemplate.UpdateInput
}

func (o *savedOps) Create(_ context.Context, in sessiontemplate.CreateInput) (sessiontemplate.SessionTemplate, error) {
	o.created = append(o.created, in)
	return sessiontemplate.SessionTemplate{IngressFrontends: in.IngressFrontends}, nil
}

func (o *savedOps) Update(_ context.Context, _ entity.SessionTemplateID, in sessiontemplate.UpdateInput) (sessiontemplate.SessionTemplate, error) {
	o.updated = append(o.updated, in)
	return sessiontemplate.SessionTemplate{}, nil
}

func TestRequestRejectsANameAndAPortOfAnIngressFrontend(t *testing.T) {
	ops := &savedOps{}
	mux := http.NewServeMux()
	Mount(mux, "", ops, validate.New())
	send := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		mux.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	item := `"app_name":"web","ingress_gateway_group_id":"` + uuid.Must(uuid.NewV7()).String() + `"`
	create := func(list string) string {
		return `{"name":"t","session_type":"interactive","cluster_mode":"single_node",` +
			`"kernel_groups":[{"role":"main","replica_count":1}],"ingress_frontends":` + list + `}`
	}
	one := "/v2/session-templates/" + uuid.Must(uuid.NewV7()).String()

	for _, member := range []string{`"subdomain":"a"`, `"port":443`, `"port_enforcement":"strict"`} {
		list := `[{` + item + `,` + member + `}]`
		code, body := send(http.MethodPost, "/v2/session-templates", create(list))
		require.Equal(t, http.StatusBadRequest, code, "%s: %s", member, body)
		code, body = send(http.MethodPatch, one, `{"ingress_frontends":`+list+`}`)
		require.Equal(t, http.StatusBadRequest, code, "%s: %s", member, body)
	}
	require.Empty(t, ops.created)
	require.Empty(t, ops.updated)

	code, body := send(http.MethodPost, "/v2/session-templates", create(`[{`+item+`}]`))
	require.Equal(t, http.StatusCreated, code, body)
	require.Len(t, ops.created[0].IngressFrontends, 1)
	for _, body := range []string{`{"tag":"x"}`, `{"ingress_frontends":null}`, `{"ingress_frontends":[]}`} {
		code, got := send(http.MethodPatch, one, body)
		require.Equal(t, http.StatusOK, code, got)
	}
	require.True(t, ops.updated[0].IngressFrontends.IsOmitted())
	require.True(t, ops.updated[1].IngressFrontends.IsNull())
	list, ok := ops.updated[2].IngressFrontends.Get()
	require.True(t, ok)
	require.NotNil(t, list)
	require.Empty(t, list)
}
