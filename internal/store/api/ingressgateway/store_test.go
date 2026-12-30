package ingressgatewaystore_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	ingressgatewayid "github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	ingressgatewaygroupid "github.com/lablup/backend.ai/internal/domain/entity/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

func TestCreateAndGet(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}

	created, err := e.store.Create(e.admin, input(to, "apps"))
	if err != nil {
		t.Fatal(err)
	}
	want := ingressgateway.IngressGateway{
		ID: created.ID, IngressGatewayGroupID: to.group, ExecutionEnvironmentID: to.cluster, Kind: ingressgateway.KindKubernetes,
		Settings: created.Settings, Gateway: &ingressgateway.Gateway{Namespace: "backend-ai", Name: "apps"},
		CreatedAt: created.CreatedAt, UpdatedAt: created.UpdatedAt,
	}
	got, err := e.store.Get(e.admin, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(created, want) || !reflect.DeepEqual(got, want) || string(got.Settings.JSON()) != `{}` {
		t.Fatalf("created = %+v, got = %+v, want %+v", created, got, want)
	}
	if want := []entity.RuntimeID{created.ID.Runtime()}; !reflect.DeepEqual(e.audit.last.Targets, want) {
		t.Errorf("audit targets = %v, want %v", e.audit.last.Targets, want)
	}
	if n := e.count(t, `SELECT count(*) FROM virtual_entities WHERE entity_type = 'ingress_gateway'`); n != 1 {
		t.Errorf("graph nodes of ingress gateways = %d, want 1", n)
	}

	missing := entity.NewID[ingressgatewayid.Kind](uuid.Must(uuid.NewV7()))
	if _, err := e.store.Get(e.admin, missing); !errors.Is(err, errcode.NotFound) {
		t.Errorf("Get of a missing ingress gateway = %v, want NotFound", err)
	}
	res, err := e.store.BulkGet(e.admin, []ingressgatewayid.IngressGatewayID{created.ID, missing})
	if err != nil || len(res.Successes) != 1 || len(res.Failed) != 1 {
		t.Errorf("BulkGet = %+v, %v", res, err)
	}
}

func TestUniqueOfACluster(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	if _, err := e.store.Create(e.admin, input(to, "apps")); err != nil {
		t.Fatal(err)
	}
	other := target{group: e.group(t, "other"), cluster: to.cluster}
	for name, in := range map[string]ingressgateway.CreateInput{
		"the same request":                        input(to, "apps"),
		"a second ingress gateway of the group":   input(to, "apps-2"),
		"a Gateway another ingress gateway names": input(other, "apps"),
	} {
		if _, err := e.store.Create(e.admin, in); !errors.Is(err, errcode.Conflict) {
			t.Errorf("%s = %v, want Conflict", name, err)
		}
	}
	elsewhere := target{group: to.group, cluster: e.cluster(t, "cluster-b", "backend-ai")}
	if _, err := e.store.Create(e.admin, input(elsewhere, "apps")); err != nil {
		t.Errorf("the Gateway name in another cluster: %v", err)
	}
}

func TestCreateRefused(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	fake := entity.NewID[entity.ExecutionEnvironmentKind](e.id(t, `INSERT INTO execution_environments (name, kind) VALUES ('fake', 'fake') RETURNING id`))
	label := strings.Repeat("a", 64)

	cases := []struct {
		name string
		edit func(in *ingressgateway.CreateInput)
		want string
	}{
		{"a missing ingress gateway group", func(in *ingressgateway.CreateInput) {
			in.IngressGatewayGroupID = entity.NewID[ingressgatewaygroupid.Kind](uuid.Must(uuid.NewV7()))
		}, "the ingress gateway group does not exist"},
		{"a missing execution environment", func(in *ingressgateway.CreateInput) {
			in.ExecutionEnvironmentID = entity.NewID[entity.ExecutionEnvironmentKind](uuid.Must(uuid.NewV7()))
		}, "the execution environment does not exist"},
		{"an environment that is not of kubernetes", func(in *ingressgateway.CreateInput) { in.ExecutionEnvironmentID = fake }, "needs a kubernetes execution environment"},
		{"a Gateway of another namespace", func(in *ingressgateway.CreateInput) { in.Gateway.Namespace = "envoy" }, "not the namespace of the execution environment"},
		{"no Gateway", func(in *ingressgateway.CreateInput) { in.Gateway = nil }, "needs a Gateway"},
		{"no kind", func(in *ingressgateway.CreateInput) { in.Kind = "" }, "not an entity extension name"},
		{"an unknown kind", func(in *ingressgateway.CreateInput) { in.Kind = "bare-metal" }, "unknown ingress gateway entity extension"},
		{"an unknown settings key", func(in *ingressgateway.CreateInput) { in.Settings = json.RawMessage(`{"listener":"a"}`) }, "settings"},
		{"settings that are no object", func(in *ingressgateway.CreateInput) { in.Settings = json.RawMessage(`[]`) }, "settings"},
		{"a long Gateway namespace", func(in *ingressgateway.CreateInput) { in.Gateway.Namespace = label }, "Gateway namespace"},
		{"a long Gateway name", func(in *ingressgateway.CreateInput) { in.Gateway.Name = strings.Repeat("a.", 127) }, "Gateway name"},
		{"a Gateway name of a bad form", func(in *ingressgateway.CreateInput) { in.Gateway.Name = "Apps_1" }, "Gateway name"},
		{"an empty Gateway name", func(in *ingressgateway.CreateInput) { in.Gateway.Name = "" }, "Gateway name"},
	}
	for _, c := range cases {
		in := input(to, "apps")
		c.edit(&in)
		_, err := e.store.Create(e.admin, in)
		if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s = %v, want InvalidInput with %q", c.name, err, c.want)
		}
	}
	e.registry.Set(ingressgateway.KindKubernetes, false)
	if _, err := e.store.Create(e.admin, input(to, "apps")); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("a disabled kind = %v, want InvalidInput", err)
	}
	if n := e.count(t, `SELECT count(*) FROM ingress_gateways`); n != 0 {
		t.Errorf("ingress gateways after the refusals = %d", n)
	}
}

func TestSuperadminWritesAndMonitorReads(t *testing.T) {
	e := newEnv(t)
	to := target{group: e.group(t, "web"), cluster: e.cluster(t, "cluster-a", "backend-ai")}
	created, err := e.store.Create(e.admin, input(to, "apps"))
	if err != nil {
		t.Fatal(err)
	}
	d := seed.NewDomain(t, e.pool, seed.Domain{})
	user := userCtx(seed.NewUser(t, e.pool, seed.User{Domain: d}), rbac.User)
	monitor := userCtx(seed.NewUser(t, e.pool, seed.User{Domain: d}), rbac.Monitor)

	for name, ctx := range map[string]context.Context{"a user": user, "a monitor": monitor} {
		if _, err := e.store.Create(ctx, input(to, "other")); !errors.Is(err, errcode.Forbidden) {
			t.Errorf("a create by %s = %v, want Forbidden", name, err)
		}
	}
	if _, err := e.store.Get(user, created.ID); !errors.Is(err, errcode.Forbidden) {
		t.Errorf("a get by a user = %v, want Forbidden", err)
	}
	if res, err := e.store.BulkGet(user, []ingressgatewayid.IngressGatewayID{created.ID}); err != nil || len(res.Successes) != 0 {
		t.Errorf("a bulk get by a user = %+v, %v", res, err)
	}
	if _, err := e.store.Get(monitor, created.ID); err != nil {
		t.Errorf("a get by a monitor: %v", err)
	}
}

// A change or a removal of the execution environment that is not committed holds the create,
// which then sees what was committed.
func TestCreateWaitsForTheExecutionEnvironment(t *testing.T) {
	e := newEnv(t)
	group := e.group(t, "web")
	for _, c := range []struct{ name, statement, want string }{
		{"renamed", `UPDATE execution_environments SET namespace = 'moved' WHERE id = $1`, "not the namespace of the execution environment"},
		{"removed", `DELETE FROM execution_environments WHERE id = $1`, "the execution environment does not exist"},
	} {
		cluster := e.cluster(t, c.name, "backend-ai")
		err := e.createDuring(t, pendingWrite{statement: c.statement, id: cluster.UUID()}, input(target{group: group, cluster: cluster}, "apps"))
		if !errors.Is(err, errcode.InvalidInput) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("a create while the environment is %s = %v, want InvalidInput with %q", c.name, err, c.want)
		}
	}
}

// pendingWrite is a statement of another transaction on one row.
type pendingWrite struct {
	statement string
	id        uuid.UUID
}

// createDuring starts the create of in while w is not committed, commits w once the create waits
// for a lock and returns the error of the create.
func (e *env) createDuring(t *testing.T, w pendingWrite, in ingressgateway.CreateInput) error {
	t.Helper()
	ctx := t.Context()
	tx, err := e.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := tx.Exec(ctx, w.statement, w.id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := e.store.Create(e.admin, in)
		done <- err
	}()
	for waiting := 0; waiting == 0; {
		select {
		case err := <-done:
			t.Fatalf("the create did not wait: %v", err)
		default:
		}
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	return <-done
}
