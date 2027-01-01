package app_test

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/lablup/backend.ai/internal/dbtest/seed"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/entity/ingress"
	"github.com/lablup/backend.ai/internal/domain/ingressgatewaygroup"
	"github.com/lablup/backend.ai/internal/domain/rbac"
	"github.com/lablup/backend.ai/internal/domain/requestctx"
)

// addressCallers adds the callers of the permission table to the fixture: the owner of the
// ingresses, the administrators of the project and the domain, a member, and the users the
// ingresses are shared with.
type addressCallers struct {
	*accessTokenFixture
	domain uuid.UUID
	ports  int
}

func (c *addressCallers) user(name string, scope entity.RuntimeID, grants ...seed.Grant) {
	c.t.Helper()
	c.users[name] = seed.NewUser(c.t, c.rows.pool, seed.User{Domain: entity.NewID[entity.DomainKind](c.domain)})
	c.auth[name] = requestctx.ActorUser{ID: c.users[name], Role: rbac.User}
	seed.NewRole(c.t, c.rows.pool, seed.Role{Scope: scope, Users: []entity.UserID{c.users[name]}, Grants: grants})
}

// ingressOfOwner makes a deployment of the project with an ingress of the owner and no address.
func (c *addressCallers) ingressOfOwner() string {
	c.t.Helper()
	c.ports++
	id := c.rows.scan(`INSERT INTO deployments (name, domain_id, project_id, resource_group_id, owner_id, desired_state, state, state_changed_at, replica_count, updated_at)
		SELECT 'own-' || gen_random_uuid(), $1, $2, id, $3, 'ready', 'ready', now(), 1, now() FROM resource_groups RETURNING id`,
		c.domain, c.project.UUID(), c.users["owner"].UUID())
	c.rows.provision(entity.RuntimeID{Type: entity.DeploymentKind{}.Type(), UUID: id}, c.project)
	of := c.rows.scan(`WITH i AS (INSERT INTO ingresses (entity_type, entity_id) VALUES ('deployment', $1) RETURNING id, entity_type, entity_id)
		INSERT INTO ingress_backends (entity_type, entity_id, port, ingress_id) SELECT entity_type, entity_id, $2::integer, id FROM i RETURNING ingress_id`, id, 8000)
	c.rows.provisionIn(entity.RuntimeID{Type: ingress.Kind{}.Type(), UUID: of}, c.project.Runtime(), c.users["owner"].Runtime())
	return of.String()
}

func (c *addressCallers) addREST(user, ingressID string) answer {
	c.t.Helper()
	return c.rest(user, http.MethodPost, "ingresses/"+ingressID+"/ingress-frontends", `{"ingress_gateway_group_id":"`+c.group.String()+`"}`)
}

func (c *addressCallers) addGQL(user, ingressID string) answer {
	c.t.Helper()
	return c.gql(user, `mutation($id: UUID!, $input: CreateIngressFrontendInput!) { createIngressFrontend(ingressId: $id, input: $input) { fieldId ingressId } }`,
		map[string]any{"id": ingressID, "input": map[string]any{"ingressGatewayGroupId": c.group}})
}

// shareRead shares the ingress with the user with the READ alone and accepts the share.
func (c *addressCallers) shareRead(ingressID, user string) {
	c.t.Helper()
	r := as(c.t, "admin").do(http.MethodPost, c.base+"/v2/entity-shares",
		`{"target_entity_type":"ingress","target_entity_id":"`+ingressID+`","permissions":["read"],"recipient":{"user_id":"`+c.users[user].String()+`"}}`)
	wantStatus(c.t, "share", r, http.StatusCreated)
	r = as(c.t, "admin").do(http.MethodPost, c.base+"/v2/entity-shares/"+r.body["id"].(string)+"/accept", "")
	wantStatus(c.t, "accept", r, http.StatusOK)
}

// TestServerDecidesTheAddressesOfAnIngressByItsPermission adds, updates and releases an address
// over both APIs as each caller. The UPDATE of the ingress decides, and the UPDATE of the
// deployment does not.
//
//nolint:paralleltest // newAccessTokenFixture replaces the default logger
func TestServerDecidesTheAddressesOfAnIngressByItsPermission(t *testing.T) {
	f := &addressCallers{accessTokenFixture: newAccessTokenFixture(t)}
	f.domain = f.rows.scan(`SELECT domain_id FROM users WHERE id = $1`, f.admin.UUID())
	f.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		VALUES ($1, 'domain', $2) ON CONFLICT DO NOTHING`, f.group, f.domain)
	groupRead := seed.Grant{On: ingressgatewaygroup.Type(), Perm: rbac.PermissionRead}
	all := func() []seed.Grant {
		out := []seed.Grant{groupRead}
		for _, perm := range []rbac.Permission{rbac.PermissionRead, rbac.PermissionUpdate, rbac.PermissionCreate, rbac.PermissionSoftDelete, rbac.PermissionHardDelete} {
			out = append(out, seed.Grant{On: ingress.Kind{}.Type(), Perm: perm})
		}
		return out
	}()
	owner := seed.NewUser(t, f.rows.pool, seed.User{Domain: entity.NewID[entity.DomainKind](f.domain)})
	f.users["owner"], f.auth["owner"] = owner, requestctx.ActorUser{ID: owner, Role: rbac.User}
	seed.NewRole(t, f.rows.pool, seed.Role{Scope: owner.Runtime(), Users: []entity.UserID{owner}, Grants: all})
	f.user("project admin", f.project.Runtime(), all...)
	f.user("domain admin", entity.NewID[entity.DomainKind](f.domain).Runtime(), all...)
	// The member preset holds the CREATE of the ingresses; the deployment permissions are all
	// the member holds beside it.
	f.user("member", f.project.Runtime(), groupRead,
		seed.Grant{On: ingress.Kind{}.Type(), Perm: rbac.PermissionCreate},
		seed.Grant{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionRead},
		seed.Grant{On: entity.DeploymentKind{}.Type(), Perm: rbac.PermissionUpdate})
	f.newUser("sharee")
	f.newUser("read sharee")
	// targeter has every permission on the deployments and none on the ingresses.

	const (
		allowed  = 0
		readOnly = http.StatusForbidden
		unseen   = http.StatusBadRequest
	)
	table := []struct {
		caller string
		want   int
	}{
		{"owner", allowed}, {"project admin", allowed}, {"domain admin", allowed}, {"admin", allowed}, {"sharee", allowed},
		{"read sharee", readOnly}, {"monitor", readOnly},
		{"member", unseen}, {"targeter", unseen},
	}
	missing := uuid.Must(uuid.NewV7()).String()
	next := f.rows.scan(`INSERT INTO ingress_gateway_groups (name, purpose, network, wildcard_domain)
		VALUES ('next', 'authenticated', 'internal', 'next.example.com') RETURNING id`)
	f.exec(`INSERT INTO entity_ingress_gateway_group_relations (ingress_gateway_group_id, entity_type, entity_id)
		VALUES ($1, 'domain', $2), ($1, 'project', $3)`, next, f.domain, f.project.UUID())
	for _, c := range table {
		// ingresses of the owner, one for each API, shared as the caller needs.
		made := func() string {
			id := f.ingressOfOwner()
			switch c.caller {
			case "sharee":
				f.share(id, "sharee")
			case "read sharee":
				f.shareRead(id, "read sharee")
			}
			return id
		}
		byRest, byGQL := made(), made()
		rest, gql := f.addREST(c.caller, byRest), f.addGQL(c.caller, byGQL)
		if c.want != allowed {
			require.Equal(t, c.want, rest.status, "%s: add over REST, code %q", c.caller, rest.code)
			require.Equal(t, rest.code, gql.code, "%s: add over GraphQL", c.caller)
			if c.want == unseen {
				noneRest, noneGQL := f.addREST(c.caller, missing), f.addGQL(c.caller, missing)
				require.Equal(t, rest.status, noneRest.status, "%s: add to a missing ingress", c.caller)
				require.Equal(t, rest.code, noneRest.code, "%s: add to a missing ingress", c.caller)
				require.Equal(t, rest.data["msg"], noneRest.data["msg"], "%s: add to a missing ingress", c.caller)
				require.Equal(t, gql.code, noneGQL.code, "%s: add to a missing ingress", c.caller)
			}
			// The addresses of the refused are made by the owner.
			rest, gql = f.addREST("owner", byRest), f.addGQL("owner", byGQL)
		} else {
			require.Equal(t, http.StatusCreated, rest.status, "%s: add over REST, code %q", c.caller, rest.code)
			require.Empty(t, gql.code, "%s: add over GraphQL", c.caller)
			require.Equal(t, byRest, rest.data["ingress_id"], "%s: the ingress of the address", c.caller)
			require.Equal(t, byGQL, gql.data["ingressId"], "%s: the ingress of the address", c.caller)
		}
		require.Equal(t, http.StatusCreated, rest.status, c.caller)
		restID, gqlID := rest.data["id"].(string), gql.data["fieldId"].(string)

		updated := f.rest(c.caller, http.MethodPatch, "ingress-frontends/"+restID, `{"subdomain":"r-`+uuid.Must(uuid.NewV7()).String()[24:]+`"}`)
		gqlUpdated := f.gql(c.caller, `mutation($id: UUID!, $input: UpdateIngressFrontendInput!) { updateIngressFrontend(id: $id, input: $input) { fieldId } }`,
			map[string]any{"id": gqlID, "input": map[string]any{"subdomain": "g-" + uuid.Must(uuid.NewV7()).String()[24:]}})
		move := func(id string) answer {
			return f.rest(c.caller, http.MethodPost, "ingress-frontends/"+id+"/move", `{"ingress_gateway_group_id":"`+next.String()+`"}`)
		}
		gqlMove := func(id string) answer {
			return f.gql(c.caller, `mutation($id: UUID!, $input: MoveIngressFrontendInput!) { moveIngressFrontend(id: $id, input: $input) { fieldId } }`,
				map[string]any{"id": id, "input": map[string]any{"ingressGatewayGroupId": next}})
		}
		moved, gqlMoved := move(restID), gqlMove(gqlID)
		if c.want == unseen {
			noneREST, noneGQL := move(missing), gqlMove(missing)
			require.Equal(t, moved.status, noneREST.status, "%s: move of a missing frontend", c.caller)
			require.Equal(t, moved.code, noneREST.code, "%s: move of a missing frontend", c.caller)
			require.Equal(t, moved.data["msg"], noneREST.data["msg"], "%s: move of a missing frontend", c.caller)
			require.Equal(t, gqlMoved.code, noneGQL.code, "%s: move of a missing frontend", c.caller)
		}
		purged := f.rest(c.caller, http.MethodPost, "ingress-frontends/"+restID+"/purge", "")
		gqlPurged := f.gql(c.caller, `mutation($id: UUID!) { purgeIngressFrontend(id: $id) { fieldId } }`, map[string]any{"id": gqlID})
		if c.want == allowed {
			require.Equal(t, http.StatusOK, updated.status, "%s: update, code %q", c.caller, updated.code)
			require.Empty(t, gqlUpdated.code, "%s: update over GraphQL", c.caller)
			require.Equal(t, http.StatusOK, moved.status, "%s: move, code %q", c.caller, moved.code)
			require.Empty(t, gqlMoved.code, "%s: move over GraphQL", c.caller)
			require.Equal(t, http.StatusAccepted, purged.status, "%s: purge, code %q", c.caller, purged.code)
			require.Empty(t, gqlPurged.code, "%s: purge over GraphQL", c.caller)
			continue
		}
		require.Equal(t, c.want, updated.status, "%s: update, code %q", c.caller, updated.code)
		require.Equal(t, updated.code, gqlUpdated.code, "%s: update over GraphQL", c.caller)
		require.Equal(t, c.want, moved.status, "%s: move, code %q", c.caller, moved.code)
		require.Equal(t, moved.code, gqlMoved.code, "%s: move over GraphQL", c.caller)
		require.Equal(t, c.want, purged.status, "%s: purge, code %q", c.caller, purged.code)
		require.Equal(t, purged.code, gqlPurged.code, "%s: purge over GraphQL", c.caller)
	}
}
