package domainstore_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/domain/entity"
)

func TestCreateAllowsTheDefaultAuthenticatedIngressGatewayGroup(t *testing.T) {
	e := newEnv(t)
	d := e.create(t, "team")
	if got, want := allowedGroups(t, e.pool, d.ID.Runtime()), "default-authenticated:true:true"; got != want {
		t.Errorf("groups of the domain = %q, want %q", got, want)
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
