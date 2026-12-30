-- BEP-1092: the shared entrance of a cluster is `ingress_gateway` and its group is
-- `ingress_gateway_group`; `ingress` is free for the entity of one app. The tables, columns,
-- constraints and indexes are renamed with no copy of rows. The graph nodes of the two types are
-- replaced by nodes of the new types, and every column that keeps an entity type, the kind of an
-- entity extension or the name of an action of the two entities takes the new name.
--
-- Stop the manager and the worker: an old one reads the old tables and writes the old names.

-- +goose Up

ALTER TABLE public.ingress_groups RENAME TO ingress_gateway_groups;
ALTER TABLE public.ingresses RENAME TO ingress_gateways;
ALTER TABLE public.entity_ingress_group_relations RENAME TO entity_ingress_gateway_group_relations;

ALTER TABLE public.ingress_gateways RENAME COLUMN ingress_group_id TO ingress_gateway_group_id;
ALTER TABLE public.entity_ingress_gateway_group_relations RENAME COLUMN ingress_group_id TO ingress_gateway_group_id;
ALTER TABLE public.ingress_frontends RENAME COLUMN ingress_group_id TO ingress_gateway_group_id;
ALTER TABLE public.ingress_frontends RENAME COLUMN previous_ingress_group_id TO previous_ingress_gateway_group_id;
ALTER TABLE public.ingress_frontend_subdomains RENAME COLUMN ingress_group_id TO ingress_gateway_group_id;
ALTER TABLE public.ingress_frontend_ports RENAME COLUMN ingress_group_id TO ingress_gateway_group_id;
ALTER TABLE public.session_apps RENAME COLUMN ingress_group_id TO ingress_gateway_group_id;
ALTER TABLE public.ingress_component_tokens RENAME COLUMN ingress_id TO ingress_gateway_id;
ALTER TABLE public.ingress_gateway_auths RENAME COLUMN ingress_id TO ingress_gateway_id;

-- A name over 63 bytes is shortened here, not by PostgreSQL.
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT pk_ingress_groups TO pk_ingress_gateway_groups;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT uq_ingress_groups_name TO uq_ingress_gateway_groups_name;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT uq_ingress_groups_wildcard_domain TO uq_ingress_gateway_groups_wildcard_domain;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT ck_ingress_groups_name TO ck_ingress_gateway_groups_name;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT ck_ingress_groups_purpose TO ck_ingress_gateway_groups_purpose;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT ck_ingress_groups_network TO ck_ingress_gateway_groups_network;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT ck_ingress_groups_wildcard_domain TO ck_ingress_gateway_groups_wildcard_domain;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT ck_ingress_groups_https_ports TO ck_ingress_gateway_groups_https_ports;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT ck_ingress_groups_tcp_ports TO ck_ingress_gateway_groups_tcp_ports;
ALTER TABLE public.ingress_gateway_groups RENAME CONSTRAINT ck_ingress_groups_ports_disjoint TO ck_ingress_gateway_groups_ports_disjoint;
ALTER INDEX public.uq_ingress_groups_default_purpose RENAME TO uq_ingress_gateway_groups_default_purpose;
ALTER INDEX public.ix_ingress_groups_created_at RENAME TO ix_ingress_gateway_groups_created_at;

ALTER TABLE public.ingress_gateways RENAME CONSTRAINT pk_ingresses TO pk_ingress_gateways;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT uq_ingresses_ingress_group_id_execution_environment_id TO uq_ingress_gateways_group_id_execution_environment_id;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT uq_ingresses_gateway TO uq_ingress_gateways_gateway;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT fk_ingresses_ingress_group_id_ingress_groups TO fk_ingress_gateways_group_id_ingress_gateway_groups;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT fk_ingresses_execution_environment_id_execution_environments TO fk_ingress_gateways_environment_id_execution_environments;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT ck_ingresses_kind TO ck_ingress_gateways_kind;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT ck_ingresses_settings_object TO ck_ingress_gateways_settings_object;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT ck_ingresses_settings_size TO ck_ingress_gateways_settings_size;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT ck_ingresses_gateway_namespace TO ck_ingress_gateways_gateway_namespace;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT ck_ingresses_gateway_name TO ck_ingress_gateways_gateway_name;
ALTER TABLE public.ingress_gateways RENAME CONSTRAINT ck_ingresses_kubernetes_gateway TO ck_ingress_gateways_kubernetes_gateway;
ALTER INDEX public.ix_ingresses_settings RENAME TO ix_ingress_gateways_settings;
ALTER INDEX public.ix_ingresses_created_at RENAME TO ix_ingress_gateways_created_at;

ALTER TABLE public.entity_ingress_gateway_group_relations RENAME CONSTRAINT pk_entity_ingress_group_relations TO pk_entity_ingress_gateway_group_relations;
ALTER TABLE public.entity_ingress_gateway_group_relations RENAME CONSTRAINT fk_entity_ingress_group_relations_ingress_group_id TO fk_entity_ingress_gateway_group_relations_group_id;
ALTER TABLE public.entity_ingress_gateway_group_relations RENAME CONSTRAINT fk_entity_ingress_group_relations_virtual_entities TO fk_entity_ingress_gateway_group_relations_virtual_entities;
ALTER TABLE public.entity_ingress_gateway_group_relations RENAME CONSTRAINT ck_entity_ingress_group_relations_entity_type TO ck_entity_ingress_gateway_group_relations_entity_type;
ALTER INDEX public.ix_entity_ingress_group_relations_entity RENAME TO ix_entity_ingress_gateway_group_relations_entity;

ALTER TABLE public.ingress_frontends RENAME CONSTRAINT uq_ingress_frontends_ingress_backend_id_ingress_group_id TO uq_ingress_frontends_backend_id_ingress_gateway_group_id;
ALTER TABLE public.ingress_frontends RENAME CONSTRAINT fk_ingress_frontends_ingress_group_id_ingress_groups TO fk_ingress_frontends_group_id_ingress_gateway_groups;
ALTER TABLE public.ingress_frontends RENAME CONSTRAINT fk_ingress_frontends_previous_ingress_group_id_ingress_groups TO fk_ingress_frontends_previous_group_id_ingress_gateway_groups;
ALTER INDEX public.ix_ingress_frontends_ingress_group_id RENAME TO ix_ingress_frontends_ingress_gateway_group_id;
ALTER INDEX public.ix_ingress_frontends_previous_ingress_group_id RENAME TO ix_ingress_frontends_previous_ingress_gateway_group_id;
ALTER TABLE public.ingress_frontend_subdomains RENAME CONSTRAINT fk_ingress_frontend_subdomains_ingress_group_id_ingress_groups TO fk_ingress_frontend_subdomains_group_id_ingress_gateway_groups;
ALTER INDEX public.uq_ingress_frontend_ports_ingress_group_id_port RENAME TO uq_ingress_frontend_ports_ingress_gateway_group_id_port;
ALTER TABLE public.ingress_frontend_ports RENAME CONSTRAINT fk_ingress_frontend_ports_ingress_group_id_ingress_groups TO fk_ingress_frontend_ports_group_id_ingress_gateway_groups;
ALTER INDEX public.ix_ingress_frontend_ports_ingress_group_id RENAME TO ix_ingress_frontend_ports_ingress_gateway_group_id;
ALTER TABLE public.session_apps RENAME CONSTRAINT fk_session_apps_ingress_group_id_ingress_groups TO fk_session_apps_group_id_ingress_gateway_groups;
ALTER INDEX public.ix_session_apps_ingress_group_id RENAME TO ix_session_apps_ingress_gateway_group_id;
ALTER TABLE public.ingress_component_tokens RENAME CONSTRAINT fk_ingress_component_tokens_ingress_id_ingresses TO fk_ingress_component_tokens_gateway_id_ingress_gateways;
ALTER TABLE public.ingress_gateway_auths RENAME CONSTRAINT fk_ingress_gateway_auths_ingress_id_ingresses TO fk_ingress_gateway_auths_gateway_id_ingress_gateways;
ALTER INDEX public.ix_ingress_gateway_auths_ingress_id RENAME TO ix_ingress_gateway_auths_ingress_gateway_id;

-- The nodes of the two types are added under the new types, everything of the graph moves to them
-- and the old nodes are deleted: a node is not renamed, since shares refer to it by type and id.
-- +goose StatementBegin
DO $$
DECLARE
    nodes bigint;
    records bigint;
BEGIN
    CREATE TEMPORARY TABLE ingress_types (old text PRIMARY KEY, new text NOT NULL) ON COMMIT DROP;
    INSERT INTO pg_temp.ingress_types (old, new)
    VALUES ('ingress', 'ingress_gateway'), ('ingress_group', 'ingress_gateway_group');

    CREATE TEMPORARY TABLE ingress_nodes ON COMMIT DROP AS
    SELECT v.id AS old_id, public.uuid_generate_v7() AS new_id, t.new AS new_type, v.entity_id, v.created_at
    FROM public.virtual_entities v
    JOIN pg_temp.ingress_types t ON t.old = v.entity_type;
    SELECT pg_catalog.count(*) INTO nodes FROM pg_temp.ingress_nodes;

    INSERT INTO public.virtual_entities (id, entity_type, entity_id, created_at)
    SELECT n.new_id, n.new_type, n.entity_id, n.created_at FROM pg_temp.ingress_nodes n;

    UPDATE public.entity_memberships e SET
        virtual_entity_id = COALESCE((SELECT n.new_id FROM pg_temp.ingress_nodes n WHERE n.old_id = e.virtual_entity_id), e.virtual_entity_id),
        member_entity_id = COALESCE((SELECT n.new_id FROM pg_temp.ingress_nodes n WHERE n.old_id = e.member_entity_id), e.member_entity_id)
    WHERE e.virtual_entity_id IN (SELECT old_id FROM pg_temp.ingress_nodes)
        OR e.member_entity_id IN (SELECT old_id FROM pg_temp.ingress_nodes);

    UPDATE public.scope_bindings b SET
        virtual_entity_id = COALESCE((SELECT n.new_id FROM pg_temp.ingress_nodes n WHERE n.old_id = b.virtual_entity_id), b.virtual_entity_id),
        scope_entity_id = COALESCE((SELECT n.new_id FROM pg_temp.ingress_nodes n WHERE n.old_id = b.scope_entity_id), b.scope_entity_id)
    WHERE b.virtual_entity_id IN (SELECT old_id FROM pg_temp.ingress_nodes)
        OR b.scope_entity_id IN (SELECT old_id FROM pg_temp.ingress_nodes);

    UPDATE public.entity_shares s SET target_entity_type = t.new
    FROM pg_temp.ingress_types t WHERE s.target_entity_type = t.old;
    UPDATE public.entity_shares s SET recipient_entity_type = t.new
    FROM pg_temp.ingress_types t WHERE s.recipient_entity_type = t.old;
    UPDATE public.roles r SET scope_type = t.new
    FROM pg_temp.ingress_types t WHERE r.scope_type = t.old;

    DELETE FROM public.virtual_entities v USING pg_temp.ingress_nodes n WHERE v.id = n.old_id;

    UPDATE public.permissions p SET entity_type = t.new
    FROM pg_temp.ingress_types t WHERE p.entity_type = t.old;
    UPDATE public.role_permission_presets p SET entity_type = t.new
    FROM pg_temp.ingress_types t WHERE p.entity_type = t.old;
    UPDATE public.role_presets p SET scope_type = t.new
    FROM pg_temp.ingress_types t WHERE p.scope_type = t.old;
    UPDATE public.entity_labels l SET entity_type = t.new
    FROM pg_temp.ingress_types t WHERE l.entity_type = t.old;
    UPDATE public.entity_fields f SET entity_type = t.new
    FROM pg_temp.ingress_types t WHERE f.entity_type = t.old;

    UPDATE public.audit_logs a SET entity_type = t.new
    FROM pg_temp.ingress_types t WHERE a.entity_type = t.old;
    GET DIAGNOSTICS records = ROW_COUNT;
    UPDATE public.audit_log_scopes a SET scope_type = t.new
    FROM pg_temp.ingress_types t WHERE a.scope_type = t.old;

    UPDATE public.transition_history h SET target_type = t.new
    FROM pg_temp.ingress_types t WHERE h.target_type = t.old;
    UPDATE public.runtime_objects o SET target_type = t.new
    FROM pg_temp.ingress_types t WHERE o.target_type = t.old;
    UPDATE public.runtime_observations o SET target_type = t.new
    FROM pg_temp.ingress_types t WHERE o.target_type = t.old;
    UPDATE public.notification_deliveries d SET target_type = t.new
    FROM pg_temp.ingress_types t WHERE d.target_type = t.old;

    -- The kind of the entity extensions of ingresses: whether one is enabled is kept.
    UPDATE public.entity_extensions SET kind = 'ingress_gateway' WHERE kind = 'ingress';

    UPDATE public.audit_logs a SET action_name = m.new
    FROM (VALUES
        ('create_ingress', 'create_ingress_gateway'),
        ('get_ingress', 'get_ingress_gateway'),
        ('bulk_get_ingresses', 'bulk_get_ingress_gateways'),
        ('update_ingress', 'update_ingress_gateway'),
        ('purge_ingress', 'purge_ingress_gateway'),
        ('list_ingresses_under', 'list_ingress_gateways_under'),
        ('search_ingresses', 'search_ingress_gateways'),
        ('read_ingress_group_for_ingress', 'read_ingress_gateway_group_for_ingress_gateway'),
        ('read_execution_environment_for_ingress', 'read_execution_environment_for_ingress_gateway'),
        ('create_ingress_group', 'create_ingress_gateway_group'),
        ('get_ingress_group', 'get_ingress_gateway_group'),
        ('bulk_get_ingress_groups', 'bulk_get_ingress_gateway_groups'),
        ('update_ingress_group', 'update_ingress_gateway_group'),
        ('purge_ingress_group', 'purge_ingress_gateway_group'),
        ('search_ingress_groups', 'search_ingress_gateway_groups'),
        ('search_project_usable_ingress_groups', 'search_project_usable_ingress_gateway_groups'),
        ('search_allowed_ingress_groups', 'search_allowed_ingress_gateway_groups'),
        ('link_domain_ingress_group', 'link_domain_ingress_gateway_group'),
        ('link_project_ingress_group', 'link_project_ingress_gateway_group'),
        ('unlink_domain_ingress_group', 'unlink_domain_ingress_gateway_group'),
        ('unlink_project_ingress_group', 'unlink_project_ingress_gateway_group'),
        ('search_ingress_group_domains', 'search_ingress_gateway_group_domains'),
        ('search_ingress_group_projects', 'search_ingress_gateway_group_projects')
    ) AS m (old, new)
    WHERE a.action_name = m.old;

    RAISE NOTICE 'renamed the types of % ingress and ingress group nodes and % audit records', nodes, records;
END
$$;
-- +goose StatementEnd
