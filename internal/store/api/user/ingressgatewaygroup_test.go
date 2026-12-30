package userstore_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/user"
)

// personalGroups is the groups the personal project of the user may use.
func (e env) personalGroups(t *testing.T, u entity.UserID) string {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(t.Context(), `SELECT id FROM projects WHERE creator_id = $1 AND type = 'personal'`, u.UUID()).Scan(&id)
	if err != nil {
		t.Fatal(err)
	}
	return allowedGroups(t, e.pool, entity.NewID[entity.ProjectKind](id).Runtime())
}

func TestThePersonalProjectMayUseTheDefaultAuthenticatedIngressGatewayGroup(t *testing.T) {
	e := newEnv(t)
	d := newDomain(t, e.pool)
	created := e.create(t, d)
	name := "u" + suffix()
	logged, err := e.createLoginUser(t, user.CreateInput{DomainID: d, Email: name + "@example.com", Username: name, Role: ptr(user.RoleUser)})
	if err != nil {
		t.Fatal(err)
	}
	for how, id := range map[string]entity.UserID{"a create": created.ID, "a login": logged.ID} {
		if got, want := e.personalGroups(t, id), "default-authenticated:true:true"; got != want {
			t.Errorf("groups of the personal project of %s = %q, want %q", how, got, want)
		}
	}
}

// allowedGroups is the groups the holder may use, each with whether the holder governs it
// under READ and shares it with READ, as a relation the API makes.
func allowedGroups(t *testing.T, pool *pgxpool.Pool, holder entity.RuntimeID) string {
	t.Helper()
	var out string
	if err := pool.QueryRow(t.Context(), `SELECT coalesce(string_agg(g.name || ':' || (b.virtual_entity_id IS NOT NULL)::text || ':' || (c.membership_id IS NOT NULL)::text, ',' ORDER BY g.name), '')
		FROM entity_ingress_gateway_group_relations r
		JOIN ingress_gateway_groups g ON g.id = r.ingress_gateway_group_id
		JOIN virtual_entities gn ON gn.entity_type = 'ingress_gateway_group' AND gn.entity_id = g.id
		JOIN virtual_entities sn ON sn.entity_type = r.entity_type AND sn.entity_id = r.entity_id
		LEFT JOIN scope_bindings b ON b.virtual_entity_id = gn.id AND b.scope_entity_id = sn.id AND b.permission_cap = 1
		LEFT JOIN entity_memberships m ON m.virtual_entity_id = gn.id AND m.member_entity_id = sn.id AND m.capped
		LEFT JOIN entity_membership_caps c ON c.membership_id = m.id AND c.permission = 1 AND c.all_fields
		WHERE r.entity_type = $1 AND r.entity_id = $2`, string(holder.Type), holder.UUID).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
