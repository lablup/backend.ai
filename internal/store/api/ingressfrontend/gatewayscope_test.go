package ingressfrontendstore

import (
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/entity/ingressgateway"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/ingressfrontend"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// gatewayOfPublic moves the deployment of writable to a new execution environment and makes a
// kubernetes ingress gateway of the public group there, with its graph node.
func (e *env) gatewayOfPublic() ingressgateway.IngressGatewayID {
	cluster, gateway := uuid.Must(uuid.NewV7()), entity.NewID[ingressgateway.Kind](uuid.Must(uuid.NewV7()))
	e.exec(`INSERT INTO execution_environments (id, name, kind) VALUES (@id, 'cluster', 'fake')`, pgx.NamedArgs{"id": cluster})
	e.exec(`UPDATE resource_groups SET execution_environment_id = @id`, pgx.NamedArgs{"id": cluster})
	e.exec(`INSERT INTO ingress_gateways (id, ingress_gateway_group_id, execution_environment_id, kind, gateway_namespace, gateway_name)
		VALUES (@id, @group, @cluster, 'kubernetes', 'bai', 'gw')`, pgx.NamedArgs{"id": gateway.UUID(), "group": e.public.UUID(), "cluster": cluster})
	e.f.Provision(gateway.Runtime())
	return gateway
}

// A role of an ingress gateway with the UPDATE of ingresses reaches the ingresses that use it,
// which the search of the ingress gateway also answers.
func TestGatewayRoleUpdatesOnlyTheIngressesThatUseTheGateway(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.writable()
	e.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT @group, entity_type, entity_id FROM entity_ingress_gateway_group_relations WHERE ingress_gateway_group_id = @public`,
		pgx.NamedArgs{"group": e.private.UUID(), "public": e.public.UUID()})
	gateway := e.gatewayOfPublic()
	create := func(port int, group ingressfrontend.CreateInput) ingressfrontend.Ingress {
		got, err := e.store.CreateIngress(e.admin, ingressfrontend.CreateIngressInput{
			DeploymentID: entity.NewID[entity.DeploymentKind](e.mine.UUID), TargetPort: &port,
			Frontends: []ingressfrontend.CreateInput{group},
		})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	// The addresses of newEnv were written with no permission graph rows.
	e.exec(`DELETE FROM ingress_frontends`, nil)
	e.exec(`DELETE FROM ingresses`, nil)
	uses := create(8000, ingressfrontend.CreateInput{GroupID: e.public})
	other := create(9000, ingressfrontend.CreateInput{GroupID: e.private})

	for _, perm := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate} {
		e.f.Grant(e.userID, gateway.Runtime(), ingress.Kind{}.Type(), perm)
	}
	rename := func(of ingressfrontend.Ingress, name string) error {
		_, err := e.store.UpdateFrontend(e.user, ingressfrontend.UpdateInput{ID: of.Frontends[0].ID, Subdomain: &name})
		return err
	}
	if err := rename(uses, "renamed"); err != nil {
		t.Errorf("UpdateFrontend of an ingress that uses the ingress gateway = %v", err)
	}
	if err := rename(other, "refused"); !errors.Is(err, errcode.InvalidInput) {
		t.Errorf("UpdateFrontend of another ingress = %v, want the invalid input of an unreadable one", err)
	}
	e.wantSearched(gateway, uses.ID)

	// A move keeps the previous ingress gateway while the url is open.
	e.exec(`UPDATE ingress_frontends SET url = 'https://old' WHERE ingress_id = @id`, pgx.NamedArgs{"id": uses.ID.UUID()})
	move := func() {
		if _, err := e.store.MoveFrontend(e.admin, ingressfrontend.MoveInput{ID: uses.Frontends[0].ID, GroupID: e.private}); err != nil {
			t.Fatal(err)
		}
	}
	move()
	e.wantSearched(gateway, uses.ID)
	if err := rename(uses, "still"); err != nil {
		t.Errorf("UpdateFrontend while the previous address is open = %v", err)
	}
}

// wantSearched checks that the ingress gateway search and the permission graph both hold ids.
func (e *env) wantSearched(gateway ingressgateway.IngressGatewayID, ids ...ingress.IngressID) {
	t := e.f.T
	t.Helper()
	res, err := e.store.SearchIngressesOfGateway(e.admin, gateway, ingressfrontend.IngressSearchInput{})
	if err != nil {
		t.Fatal(err)
	}
	var searched []ingress.IngressID
	for _, item := range res.Items {
		searched = append(searched, item.ID)
	}
	rows, err := e.pool.Query(t.Context(), `SELECT i.entity_id FROM virtual_entities s
		JOIN entity_memberships m ON m.virtual_entity_id = s.id
		JOIN virtual_entities i ON i.id = m.member_entity_id AND i.entity_type = 'ingress'
		WHERE s.entity_id = $1`, gateway.UUID())
	if err != nil {
		t.Fatal(err)
	}
	held, err := pgx.CollectRows(rows, pgx.RowTo[ingress.IngressID])
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(searched, ids) || !slices.Equal(held, ids) {
		t.Errorf("searched = %v, held = %v; want %v", searched, held, ids)
	}
}
