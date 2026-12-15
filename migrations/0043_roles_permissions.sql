-- The roles and the role presets take `state` for their delete lifetime, `user_roles` becomes
-- `role_user_relations`, and the permission-only entity types `session_metric` and
-- `agent_metric` get READ wherever `session` and `agent` have it. The permission queries of
-- the API server read these tables, so the queries change with this file.

-- +goose Up

-- roles: status becomes state.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(r.id::text || ' status ' || r.status, ', ' ORDER BY r.id) INTO bad
    FROM public.roles r
    WHERE r.status NOT IN ('active', 'inactive', 'deleted');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'roles with a status outside active, inactive and deleted: %', bad;
    END IF;

    SELECT string_agg(r.id::text || ' source ' || r.source, ', ' ORDER BY r.id) INTO bad
    FROM public.roles r
    WHERE r.source NOT IN ('system', 'custom');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'roles with a source outside system and custom: %', bad;
    END IF;

    SELECT string_agg(p.id::text || ' (' || p.name || ') template ' || p.role_name_template, ', ' ORDER BY p.id) INTO bad
    FROM public.role_presets p
    WHERE p.role_name_template IS NOT NULL
      AND regexp_replace(p.role_name_template, '\{\{\s*scope\.(id|name|type)\s*\}\}', '', 'g') ~ '\{\{|\{%|\{#';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'role presets with a name template other than scope.id, scope.name and scope.type: %', bad;
    END IF;

    SELECT string_agg(p.id::text || ' (' || p.name || ')', ', ' ORDER BY p.id) INTO bad
    FROM public.role_presets p
    WHERE p.auto_assign_to_owner AND p.scope_type <> 'project';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'role presets that assign to the owner outside the project scope: %', bad;
    END IF;

    SELECT string_agg(p.id::text || ' permission ' || p.permission, ', ' ORDER BY p.id) INTO bad
    FROM public.role_permission_presets p
    WHERE p.permission < 0;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'role permission presets with a negative permission: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.roles RENAME COLUMN status TO state;
UPDATE public.roles
SET state = CASE state WHEN 'active' THEN 'ready' ELSE 'deleted' END,
    deleted_at = CASE state WHEN 'active' THEN NULL ELSE COALESCE(deleted_at, now()) END;
ALTER TABLE public.roles
    ALTER COLUMN state TYPE character varying(16),
    ALTER COLUMN state SET DEFAULT 'ready',
    ALTER COLUMN source DROP DEFAULT,
    ADD CONSTRAINT ck_roles_state CHECK (state IN ('ready', 'deleted')),
    ADD CONSTRAINT ck_roles_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_roles_source CHECK (source IN ('system', 'custom'));
DROP INDEX public.ix_id_status;
CREATE INDEX ix_roles_created_at ON public.roles USING btree (created_at, id);
CREATE INDEX ix_roles_updated_at ON public.roles USING btree (updated_at, id);

-- user_roles becomes role_user_relations: the primary key is the pair, the id goes.
ALTER TABLE public.user_roles RENAME TO role_user_relations;
ALTER TABLE public.role_user_relations RENAME CONSTRAINT fk_user_roles_role_id_roles TO fk_role_user_relations_role_id_roles;
ALTER TABLE public.role_user_relations RENAME CONSTRAINT fk_user_roles_user_id_users TO fk_role_user_relations_user_id_users;
ALTER TABLE public.role_user_relations DROP CONSTRAINT pk_user_roles;
ALTER TABLE public.role_user_relations DROP CONSTRAINT uq_user_id_role_id;
ALTER TABLE public.role_user_relations DROP COLUMN id;
ALTER TABLE public.role_user_relations ADD CONSTRAINT pk_role_user_relations PRIMARY KEY (user_id, role_id);
CREATE INDEX ix_role_user_relations_role_id ON public.role_user_relations USING btree (role_id);

-- role_presets: deleted_at becomes state.
ALTER TABLE public.role_presets
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL;
UPDATE public.role_presets SET state = 'deleted' WHERE deleted_at IS NOT NULL;
ALTER TABLE public.role_presets
    ADD CONSTRAINT ck_role_presets_state CHECK (state IN ('ready', 'deleted')),
    ADD CONSTRAINT ck_role_presets_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_role_presets_owner_assign CHECK (NOT auto_assign_to_owner OR scope_type = 'project');
DROP INDEX public.ix_role_presets_scope_type_deleted_at;
CREATE INDEX ix_role_presets_scope_type_state ON public.role_presets USING btree (scope_type, state);
CREATE INDEX ix_role_presets_created_at ON public.role_presets USING btree (created_at, id);
CREATE INDEX ix_role_presets_updated_at ON public.role_presets USING btree (updated_at, id);

-- role_permission_presets: a row holds one bit. A row with several bits becomes a row per bit,
-- and a row with none (ignored by the permission check) goes.
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission, created_at)
SELECT p.role_preset_id, p.entity_type, (1 << b.n)::smallint, p.created_at
FROM public.role_permission_presets p
CROSS JOIN generate_series(0, 14) AS b(n)
WHERE (p.permission & (p.permission - 1)) <> 0 AND (p.permission & (1 << b.n)) <> 0
ON CONFLICT ON CONSTRAINT uq_role_permission_presets_preset_entity_op DO NOTHING;
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.role_permission_presets WHERE permission = 0;
    IF n > 0 THEN
        RAISE NOTICE 'deleted % role permission presets with no permission bit', n;
    END IF;
END
$$;
-- +goose StatementEnd
DELETE FROM public.role_permission_presets WHERE permission = 0 OR (permission & (permission - 1)) <> 0;
ALTER TABLE public.role_permission_presets
    ADD CONSTRAINT ck_role_permission_presets_single_bit CHECK (permission > 0 AND (permission::integer & (permission - 1)) = 0);

-- session_metric and agent_metric have READ where session and agent have it. A READ limited
-- to some fields of the session or the agent does not carry over.
INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
SELECT p.role_preset_id, m.metric_type, p.permission
FROM public.role_permission_presets p
JOIN (VALUES ('session', 'session_metric'), ('agent', 'agent_metric')) AS m(entity_type, metric_type) ON m.entity_type = p.entity_type
WHERE p.permission = 1
ON CONFLICT ON CONSTRAINT uq_role_permission_presets_preset_entity_op DO NOTHING;

INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
SELECT p.role_id, m.metric_type, p.permission, true
FROM public.permissions p
JOIN (VALUES ('session', 'session_metric'), ('agent', 'agent_metric')) AS m(entity_type, metric_type) ON m.entity_type = p.entity_type
WHERE p.permission = 1 AND p.all_fields
ON CONFLICT ON CONSTRAINT uq_permissions_role_entity_permission DO NOTHING;
