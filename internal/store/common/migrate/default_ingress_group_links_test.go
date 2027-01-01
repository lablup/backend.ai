package migrate_test

import (
	"database/sql"
	"testing"
)

const defaultLinksStep = "default_ingress_group_links"

// holderGroups is the groups a domain or a project may use, each with the govern edge and the
// share under READ that a relation made through the API has.
func holderGroups(t *testing.T, db *sql.DB, holder struct{ kind, id string }) string {
	t.Helper()
	var out string
	if err := db.QueryRowContext(t.Context(), `SELECT coalesce(string_agg(g.name || ':' || (b.virtual_entity_id IS NOT NULL)::text || ':' || (c.membership_id IS NOT NULL)::text, ',' ORDER BY g.name), '')
		FROM public.entity_ingress_group_relations r
		JOIN public.ingress_groups g ON g.id = r.ingress_group_id
		JOIN public.virtual_entities gn ON gn.entity_type = 'ingress_group' AND gn.entity_id = g.id
		JOIN public.virtual_entities sn ON sn.entity_type = r.entity_type AND sn.entity_id = r.entity_id
		LEFT JOIN public.scope_bindings b ON b.virtual_entity_id = gn.id AND b.scope_entity_id = sn.id AND b.permission_cap = 1
		LEFT JOIN public.entity_memberships m ON m.virtual_entity_id = gn.id AND m.member_entity_id = sn.id AND m.capped
		LEFT JOIN public.entity_membership_caps c ON c.membership_id = m.id AND c.permission = 1 AND c.all_fields
		WHERE r.entity_type = $1 AND r.entity_id = $2`, holder.kind, holder.id).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// A domain or a project that may use no group gets the default authenticated one; one that may
// use any group keeps its relations.
func TestMigration0122DefaultIngressGatewayGroupLinksMigration(t *testing.T) {
	t.Parallel()
	db := openBefore(t, defaultLinksStep)
	unlinked := queryID(t, db, `INSERT INTO public.domains (name, state) VALUES ('unlinked', 'ready') RETURNING id`)
	public := queryID(t, db, `INSERT INTO public.domains (name, state) VALUES ('public-only', 'ready') RETURNING id`)
	mustExec(t, db, `INSERT INTO public.project_resource_policies (name, max_vfolder_count, max_quota_scope_size, max_network_count) VALUES ('pp', 0, 0, 0)`)
	project := queryID(t, db, `INSERT INTO public.projects (name, total_resource_slots, allowed_vfolder_hosts, resource_policy, type, domain_id)
		VALUES ('p1', '{}', '{}', 'pp', 'general', $1) RETURNING id`, unlinked)
	mustExec(t, db, `INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('domain', $1), ('domain', $2), ('project', $3)`, unlinked, public, project)
	mustExec(t, db, `INSERT INTO public.entity_ingress_group_relations (ingress_group_id, entity_type, entity_id)
		SELECT id, 'domain', $1 FROM public.ingress_groups WHERE name = 'default-public'`, public)

	mustUpThrough(t, db, defaultLinksStep)

	for name, c := range map[string]struct{ kind, id, want string }{
		"a domain with no group":    {"domain", unlinked, "default-authenticated:true:true"},
		"a project with no group":   {"project", project, "default-authenticated:true:true"},
		"a domain with another one": {"domain", public, "default-public:false:false"},
	} {
		if got := holderGroups(t, db, struct{ kind, id string }{c.kind, c.id}); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
