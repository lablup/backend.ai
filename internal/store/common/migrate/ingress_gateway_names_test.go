package migrate_test

import "testing"

const ingressGatewayNamesStep = "ingress_gateway_names"

// oldIngressNameRows stores each old name once in every column the migration rewrites.
const oldIngressNameRows = `
DO $$
DECLARE g uuid; gn uuid; dn uuid; rid uuid; pid uuid; aid uuid; oid uuid; cid uuid; nid uuid;
	iid uuid := public.uuid_generate_v7();
BEGIN
	SELECT id INTO g FROM public.ingress_groups ORDER BY name LIMIT 1;
	INSERT INTO public.virtual_entities (entity_type, entity_id) VALUES ('ingress', iid) RETURNING id INTO gn;
	SELECT id INTO dn FROM public.virtual_entities WHERE entity_type = 'ingress_group' AND entity_id = g;
	INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id) VALUES (gn, gn), (dn, gn);
	INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id) VALUES (gn, gn), (gn, dn);
	INSERT INTO public.roles (name, source, scope_type, scope_id, updated_at)
		VALUES ('r', 'custom', 'ingress_group', g, now()) RETURNING id INTO rid;
	INSERT INTO public.permissions (role_id, entity_type, permission) VALUES (rid, 'ingress', 1), (rid, 'ingress_group', 1);
	INSERT INTO public.role_presets (name, scope_type) VALUES ('p', 'domain') RETURNING id INTO pid;
	INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
		VALUES (pid, 'ingress', 1), (pid, 'ingress_group', 1);
	INSERT INTO public.entity_shares (target_entity_type, target_entity_id, recipient_email, status)
		VALUES ('ingress', iid, 'a@example.com', 'pending');
	INSERT INTO public.entity_shares (target_entity_type, target_entity_id, recipient_entity_type, recipient_entity_id, status)
		VALUES ('ingress', iid, 'ingress_group', g, 'pending');
	INSERT INTO public.role_presets (name, scope_type) VALUES ('p2', 'ingress_group');
	INSERT INTO public.entity_labels (entity_type, entity_id, key, value)
		VALUES ('ingress', iid, 'k', 'v'), ('ingress_group', g, 'k', 'v');
	INSERT INTO public.entity_fields (entity_type, entity_id, field_type, field_id) VALUES ('ingress', iid::text, 'x', 'y');
	INSERT INTO public.audit_logs (entity_type, operation, action_name, action_id, description, status)
		VALUES ('ingress', 'create', 'create_ingress', public.uuid_generate_v7(), 'd', 'success') RETURNING id INTO aid;
	INSERT INTO public.audit_log_scopes (audit_log_id, scope_type, scope_id) VALUES (aid, 'ingress_group', g);
	INSERT INTO public.transition_history (target_type, target_id, category, to_state, actor_type, result)
		VALUES ('ingress', iid, 'state', 'ready', 'worker', 'success');
	INSERT INTO public.runtime_objects (external_kind, external_id, target_type, target_id)
		VALUES ('k', 'e', 'ingress', iid) RETURNING id INTO oid;
	INSERT INTO public.runtime_observations (runtime_object_id, target_type, target_id, observed_state, observed_at)
		VALUES (oid, 'ingress', iid, 'ready', now());
	INSERT INTO public.notification_channels (name, type) VALUES ('c', 'webhook') RETURNING id INTO cid;
	INSERT INTO public.notification_rules (name, rule_type, channel_id, message_template)
		VALUES ('n', 't', cid, 'm') RETURNING id INTO nid;
	INSERT INTO public.notification_deliveries (rule_id, history_id, history_created_at, target_type, target_id)
		VALUES (nid, public.uuid_generate_v7(), now(), 'ingress', iid);
	INSERT INTO public.entity_extensions (kind, name, enabled) VALUES ('ingress', 'kubernetes', false)
		ON CONFLICT DO NOTHING;
END $$`

// storedIngressTypes lists the type names of the columns the migration rewrites.
const storedIngressTypes = `
SELECT entity_type AS name FROM public.virtual_entities
UNION ALL SELECT entity_type FROM public.permissions
UNION ALL SELECT entity_type FROM public.role_permission_presets
UNION ALL SELECT scope_type FROM public.roles
UNION ALL SELECT scope_type FROM public.role_presets
UNION ALL SELECT target_entity_type FROM public.entity_shares
UNION ALL SELECT recipient_entity_type FROM public.entity_shares
UNION ALL SELECT entity_type FROM public.entity_labels
UNION ALL SELECT entity_type FROM public.entity_fields
UNION ALL SELECT entity_type FROM public.audit_logs
UNION ALL SELECT scope_type FROM public.audit_log_scopes
UNION ALL SELECT target_type FROM public.transition_history
UNION ALL SELECT target_type FROM public.runtime_objects
UNION ALL SELECT target_type FROM public.runtime_observations
UNION ALL SELECT target_type FROM public.notification_deliveries
UNION ALL SELECT kind FROM public.entity_extensions`

// The rows that hold the old type names take the new ones, and the graph edges follow the new nodes.
func TestMigration0131IngressGatewayNamesMigrationRenamesTheStoredNames(t *testing.T) {
	t.Parallel()
	db := openBefore(t, ingressGatewayNamesStep)
	mustExec(t, db, oldIngressNameRows)
	types := `SELECT count(*) FROM (` + storedIngressTypes + `) s WHERE s.name IN `
	old := count(t, db, types+`('ingress', 'ingress_group')`)
	edges := `SELECT (SELECT count(*) FROM public.entity_memberships)::text || ':' || (SELECT count(*) FROM public.scope_bindings)::text`
	var before string
	if err := db.QueryRowContext(t.Context(), edges).Scan(&before); err != nil {
		t.Fatal(err)
	}

	mustUpThrough(t, db, ingressGatewayNamesStep)

	if n := count(t, db, types+`('ingress', 'ingress_group')`); n != 0 {
		t.Errorf("rows with an old type name = %d", n)
	}
	if n := count(t, db, types+`('ingress_gateway', 'ingress_gateway_group')`); n != old {
		t.Errorf("rows with a new type name = %d, want %d", n, old)
	}
	wantText(t, db, before, edges)
	wantText(t, db, "create_ingress_gateway", `SELECT action_name FROM public.audit_logs WHERE entity_type = 'ingress_gateway'`)
}
