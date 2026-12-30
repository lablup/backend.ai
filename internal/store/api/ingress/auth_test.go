package ingressstore_test

import (
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressid "github.com/lablup/backend.ai/internal/domain/entity/ingress"
	ingressgroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgroup"
	"github.com/lablup/backend.ai/internal/domain/ingress"
)

// saveAuth writes the row of the Gateway backend-ai/gateway as the worker does.
func (e *env) saveAuth(t *testing.T, v ingress.Ingress, gateway string, auth ingress.AuthStatus) {
	t.Helper()
	e.exec(t, `INSERT INTO ingress_gateway_auths
		(execution_environment_id, gateway_namespace, gateway_name, ingress_id, token_hash, state, failure_reason)
		VALUES ($1, 'backend-ai', $2, $3, sha256('token'), $4, NULLIF($5, ''))
		ON CONFLICT (execution_environment_id, gateway_namespace, gateway_name) DO UPDATE
		SET ingress_id = EXCLUDED.ingress_id, state = EXCLUDED.state, failure_reason = EXCLUDED.failure_reason`,
		v.ExecutionEnvironmentID, gateway, v.ID, string(auth.State), auth.Reason)
}

// wantAuth checks the settings Get and BulkGet answer for id.
func (e *env) wantAuth(t *testing.T, step string, id ingressid.IngressID, want *ingress.AuthStatus) {
	t.Helper()
	got, err := e.store.Get(e.admin, id)
	if err != nil || !reflect.DeepEqual(got.Auth, want) {
		t.Errorf("%s: get = %+v, %v; want %+v", step, got.Auth, err, want)
	}
	bulk, err := e.store.BulkGet(e.admin, []ingressid.IngressID{id})
	if err != nil || len(bulk.Successes) != 1 || !reflect.DeepEqual(bulk.Successes[0].Auth, want) {
		t.Errorf("%s: bulk get = %+v, %v; want %+v", step, bulk.Successes, err, want)
	}
}

func TestAuthOfAnAuthenticatedIngress(t *testing.T) {
	e := newEnv(t)
	group := entity.NewID[ingressgroupid.Kind](e.id(t, `INSERT INTO ingress_groups (name, purpose, network)
		VALUES ('authenticated', 'authenticated', 'external') RETURNING id`))
	to := target{group: group, cluster: e.cluster(t, "one", "backend-ai")}
	pending := &ingress.AuthStatus{State: ingress.AuthPending}
	applied := &ingress.AuthStatus{State: ingress.AuthApplied}

	v, err := e.store.Create(e.admin, input(to, "first"))
	if err != nil || !reflect.DeepEqual(v.Auth, pending) {
		t.Fatalf("create = %+v, %v", v.Auth, err)
	}
	e.wantAuth(t, "no row", v.ID, pending)

	failed := ingress.AuthStatus{State: ingress.AuthFailed, Reason: "the reason"}
	e.saveAuth(t, v, "first", failed)
	e.wantAuth(t, "failed", v.ID, &failed)
	e.saveAuth(t, v, "first", *applied)
	e.wantAuth(t, "applied", v.ID, applied)
	if got, err := e.store.Update(e.admin, v.ID, ingress.UpdateInput{}); err != nil || !reflect.DeepEqual(got.Auth, applied) {
		t.Errorf("update of nothing = %+v, %v", got.Auth, err)
	}

	moved := ingress.UpdateInput{Gateway: &ingress.Gateway{Namespace: "backend-ai", Name: "second"}}
	got, err := e.store.Update(e.admin, v.ID, moved)
	if err != nil || !reflect.DeepEqual(got.Auth, pending) {
		t.Errorf("update = %+v, %v", got.Auth, err)
	}
	e.wantAuth(t, "the row of the previous Gateway", v.ID, pending)

	other := ingress.Ingress{ID: entity.NewID[ingressid.Kind](uuid.Nil), ExecutionEnvironmentID: v.ExecutionEnvironmentID}
	e.exec(t, `INSERT INTO ingress_gateway_auths
		(execution_environment_id, gateway_namespace, gateway_name, token_hash, state)
		VALUES ($1, 'backend-ai', 'second', sha256('token'), 'applied')`, other.ExecutionEnvironmentID)
	e.wantAuth(t, "a row of another ingress", v.ID, pending)

	e.saveAuth(t, v, "second", *applied)
	if got, err := e.store.Purge(e.admin, v.ID); err != nil || !reflect.DeepEqual(got.Auth, applied) {
		t.Errorf("purge = %+v, %v", got.Auth, err)
	}
}

func TestNoAuthOfAPublicIngress(t *testing.T) {
	e := newEnv(t)
	v, err := e.store.Create(e.admin, input(target{group: e.group(t, "public"), cluster: e.cluster(t, "one", "backend-ai")}, "apps"))
	if err != nil || v.Auth != nil {
		t.Fatalf("create = %+v, %v", v.Auth, err)
	}
	e.saveAuth(t, v, "apps", ingress.AuthStatus{State: ingress.AuthApplied})
	e.wantAuth(t, "public", v.ID, nil)
}
