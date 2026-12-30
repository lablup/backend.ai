package projectstore_test

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/lablup/backend.ai/internal/dbtest"
	"github.com/lablup/backend.ai/internal/domain/entity"
	"github.com/lablup/backend.ai/internal/domain/project"
)

func TestCreateAllowsTheDefaultAuthenticatedIngressGatewayGroup(t *testing.T) {
	pool := dbtest.New(t)
	s, e := newCreateStoreOn(t, pool, true)
	first, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "p" + suffix()})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := allowedGroups(t, pool, first.ID.Runtime()), "default-authenticated:true:true"; got != want {
		t.Errorf("groups of the project = %q, want %q", got, want)
	}

	// Another group takes the default mark: a later project gets that one.
	for _, q := range []string{
		`UPDATE ingress_gateway_groups SET is_default = false WHERE is_default AND purpose = 'authenticated'`,
		`WITH g AS (INSERT INTO ingress_gateway_groups (name, purpose, network, is_default) VALUES ('next', 'authenticated', 'external', true) RETURNING id)
			INSERT INTO virtual_entities (entity_type, entity_id) SELECT 'ingress_gateway_group', id FROM g`,
	} {
		if _, err := pool.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	second, err := s.Create(e.ctx, project.CreateInput{DomainID: e.domain, Name: "p" + suffix()})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := allowedGroups(t, pool, second.ID.Runtime()), "next:true:true"; got != want {
		t.Errorf("groups of the later project = %q, want %q", got, want)
	}
	if got, want := allowedGroups(t, pool, first.ID.Runtime()), "default-authenticated:true:true"; got != want {
		t.Errorf("groups of the earlier project = %q, want %q", got, want)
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
