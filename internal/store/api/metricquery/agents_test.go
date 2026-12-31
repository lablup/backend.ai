package metricquerystore_test

import (
	"testing"

	"github.com/google/uuid"

	"github.com/lablup/backend.ai/internal/domain/agentmetric"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/errcode"
	"github.com/lablup/backend.ai/internal/domain/rbac"
)

// grantAgentRead gives the user the READ of agents in the resource group.
func (e *env) grantAgentRead(user uuid.UUID) {
	e.t.Helper()
	id := e.scan(`INSERT INTO roles (name, source, state, scope_type, scope_id) VALUES (gen_random_uuid()::text, 'custom', 'ready', 'resource_group', $1) RETURNING id`, e.group)
	e.scan(`INSERT INTO permissions (role_id, entity_type, permission, all_fields) VALUES ($1, 'agent', $2, true) RETURNING role_id`, id, int16(rbac.PermissionRead))
	e.scan(`INSERT INTO role_user_relations (user_id, role_id) VALUES ($1, $2) RETURNING role_id`, user, id)
}

func TestAuthorizeAgents(t *testing.T) {
	e := newEnv(t)
	other := e.scan(`INSERT INTO data_sources (name, signal, kind, is_default) VALUES ('other', 'metric', 'prometheus', false) RETURNING id`)
	group := entity.NewID[entity.ResourceGroupKind](e.group).Runtime()
	e.provision(group)
	node := e.agent("linked", &other)
	e.provision(entity.NewID[entity.AgentKind](node).Runtime(), group)
	e.grantAgentRead(e.member)

	scopes := []agentmetric.Scope{
		{Kind: agentmetric.ScopeAgent, ID: node},
		{Kind: agentmetric.ScopeResourceGroup, ID: e.group},
		{Kind: agentmetric.ScopeGlobal},
	}
	want := []uuid.UUID{other, e.source, e.source}
	for i, scope := range scopes {
		_, err := e.store.AuthorizeAgents(e.as(e.outsider, rbac.User), agentmetric.Request{Scope: scope})
		wantKind(t, err, errcode.Forbidden)

		got, err := e.store.AuthorizeAgents(e.as(e.member, rbac.User), agentmetric.Request{Scope: scope})
		if scope.Kind == agentmetric.ScopeGlobal {
			wantKind(t, err, errcode.Forbidden)
		} else if err != nil || got.Grant.DataSource.UUID() != want[i] || got.Source.Connection.ID != got.Grant.DataSource {
			t.Fatalf("%s: got = %+v, %v", scope.Kind, got, err)
		}

		for _, role := range []rbac.SystemRole{rbac.Superadmin, rbac.Monitor} {
			got, err := e.store.AuthorizeAgents(e.as(e.admin, role), agentmetric.Request{Scope: scope})
			if err != nil || got.Grant.DataSource.UUID() != want[i] || got.Source.Connection.ID != got.Grant.DataSource {
				t.Fatalf("%s as %v: got = %+v, %v", scope.Kind, role, got, err)
			}
		}
	}
}
