package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// addedFixture is a server with web and vpn allowed and theirs serving the ports 9000 and 9001.
func addedFixture(t *testing.T) ingressFrontendFixture {
	t.Helper()
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	f.serve(f.theirs.UUID, 9000, 9001)
	_, err := f.pool.Exec(t.Context(), `INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		SELECT ingress_gateway_group_id, entity_type, entity_id FROM (SELECT $2::uuid AS ingress_gateway_group_id, r.entity_type, r.entity_id
		FROM entity_ingress_gateway_group_relations r WHERE r.ingress_gateway_group_id = $1) s`, f.web, f.vpn)
	require.NoError(t, err)
	return f
}

// With no target port and an ingress of the first port there, the frontends are added to it: the
// one with no port, else that of the number of the first port.
func TestServerAddsToTheIngressOfTheFirstPort(t *testing.T) {
	t.Parallel()
	for what, there := range map[string][]*int{
		"the one with no port":                 {nil},
		"the one of the number":                {new(9000)},
		"the one with no port beside a number": {new(9000), nil},
	} {
		t.Run(what, func(t *testing.T) {
			f := addedFixture(t)
			ids := map[bool]uuid.UUID{}
			for _, port := range there {
				ids[port == nil] = f.ingress(f.theirs, port)
			}
			want, ok := ids[true]
			if !ok {
				want = ids[false]
			}
			before := f.ingressRowsLeft()

			r := f.createIngress("admin", f.theirs.UUID, newIngress(nil, f.web))
			wantStatus(t, "add", r, http.StatusCreated)
			require.Equal(t, want.String(), r.body["id"])
			require.Equal(t, before[0], f.ingressRowsLeft()[0], "no ingress is made")
			require.Len(t, r.body["frontends"], 1)

			again := f.createIngress("admin", f.theirs.UUID, newIngress(nil, f.web))
			wantStatus(t, "the same group again", again, http.StatusConflict)
			require.Equal(t, []string{"frontends[0].ingress_gateway_group_id"}, fieldsInUse(t, again.body["data"].(map[string]any)["errors"]))
			gql := f.gql("admin", createDeploymentIngressMutation, map[string]any{"id": f.theirs.UUID, "input": newIngressGQL(nil, f.web)})
			require.Equal(t, again.body["error_code"], gqlExtensions(t, gql)["code"])
			require.Equal(t, []string{"frontends[0].ingressGatewayGroupId"}, fieldsInUse(t, gqlExtensions(t, gql)["errors"]))

			other := f.gql("admin", createDeploymentIngressMutation, map[string]any{"id": f.theirs.UUID, "input": newIngressGQL(nil, f.vpn)})
			require.Nil(t, other.body["errors"], "%v", other.body)
			require.Equal(t, want.String(), other.body["data"].(map[string]any)["createDeploymentIngress"].(map[string]any)["entityId"])
		})
	}
}

// A frontend of the number of the first port holds its group for the ingress with no port too.
func TestServerRefusesAGroupTheOtherFormOfTheFirstPortHas(t *testing.T) {
	t.Parallel()
	f := addedFixture(t)
	f.ingress(f.theirs, nil)
	numbered := f.ingress(f.theirs, new(9000))
	wantStatus(t, "of the number", f.create("admin", numbered, map[string]any{"ingress_gateway_group_id": f.web}), http.StatusCreated)
	before := f.ingressRowsLeft()

	r := f.createIngress("admin", f.theirs.UUID, newIngress(nil, f.web))
	wantStatus(t, "add", r, http.StatusConflict)
	require.Equal(t, []string{"frontends[0].ingress_gateway_group_id"}, fieldsInUse(t, r.body["data"].(map[string]any)["errors"]))
	require.Equal(t, before, f.ingressRowsLeft())
}

// An ingress being deleted and two ingresses of two first ports take no frontend.
func TestServerRefusesToAddToTheIngressOfTheFirstPort(t *testing.T) {
	t.Parallel()
	refused := func(t *testing.T, f ingressFrontendFixture) {
		t.Helper()
		before := f.ingressRowsLeft()
		for range 2 {
			wantStatus(t, "add", f.createIngress("admin", f.theirs.UUID, newIngress(nil, f.web)), http.StatusConflict)
		}
		require.Equal(t, before, f.ingressRowsLeft())
	}
	t.Run("being deleted", func(t *testing.T) {
		f := addedFixture(t)
		id := f.ingress(f.theirs, nil)
		_, err := f.pool.Exec(t.Context(), `UPDATE ingresses SET desired_state = 'purged' WHERE id = $1`, id)
		require.NoError(t, err)
		refused(t, f)
	})
	t.Run("two first ports", func(t *testing.T) {
		f := addedFixture(t)
		current := f.theirs.UUID
		_, err := f.pool.Exec(t.Context(), `WITH v AS (
				INSERT INTO deployment_revisions (deployment_id, revision_number) VALUES ($1, 2) RETURNING id),
			p AS (INSERT INTO deployment_revision_ports (deployment_revision_id, position, port, protocol)
				SELECT v.id, x.position, x.port, 'http' FROM v, (VALUES (0, 9001), (1, 9000)) x (position, port)),
			g AS (INSERT INTO session_groups (project_id, owner_user_id, placement_direction, placement_enforcement)
				SELECT project_id, owner_id, 'spread', 'preferred' FROM deployments WHERE id = $1 RETURNING id),
			r AS (INSERT INTO replica_groups (deployment_id, current_revision_id, session_group_id, state, state_changed_at)
				SELECT $1, v.id, g.id, 'ready', now() FROM v, g RETURNING id)
			UPDATE deployments SET primary_replica_group_id = r.id FROM r WHERE deployments.id = $1`, current)
		require.NoError(t, err)
		f.ingress(f.theirs, new(9000))
		f.ingress(f.theirs, new(9001))
		refused(t, f)
	})
}

// Adding to the ingress of the first port needs the UPDATE of the deployment and of that
// ingress, not the CREATE of an ingress.
func TestServerDecidesTheAddToTheIngressOfTheFirstPort(t *testing.T) {
	t.Parallel()
	f := newIngressFrontendFixture(t)
	f.allowWeb()
	// The fixture gives mine an ingress with no port, with one frontend.
	f.readsIngresses()
	f.serve(f.mine.UUID, 9000)
	var id uuid.UUID
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT ingress_id FROM ingress_frontends WHERE id = $1`, f.failed).Scan(&id))
	grant := func(on entity.Type, perm rbac.Permission) {
		seed.NewRole(t, f.pool, seed.Role{Scope: f.project.Runtime(), Users: []entity.UserID{f.member}, Grants: []seed.Grant{{On: on, Perm: perm}}})
	}
	answer := func(what string, status int) {
		t.Helper()
		wantStatus(t, what, f.createIngress("user", f.mine.UUID, newIngress(nil, f.web)), status)
	}
	grant(entity.DeploymentKind{}.Type(), rbac.PermissionUpdate)
	grant(ingress.Kind{}.Type(), rbac.PermissionCreate)
	answer("no UPDATE of the ingress", http.StatusForbidden)
	grant(ingress.Kind{}.Type(), rbac.PermissionUpdate)
	answer("both", http.StatusCreated)
	var frontends int
	require.NoError(t, f.pool.QueryRow(t.Context(), `SELECT count(*) FROM ingress_frontends WHERE ingress_id = $1`, id).Scan(&frontends))
	require.Equal(t, 2, frontends)
}
