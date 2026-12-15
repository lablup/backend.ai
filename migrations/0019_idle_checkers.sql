-- The idle checker: the settings leave the spec document, the preset is a foreign key and the binding
-- points at a node of the permission graph. The session lifetime and the idle timeout of the
-- keypair resource policies become idle checkers bound to the users of the policy. The policies
-- stay where they are: another area deletes them.

-- +goose Up

-- A preset the checker names must exist.
-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT c.id, c.name, c.spec #>> '{utilization,threshold,preset_id}' AS preset_id INTO bad
    FROM public.idle_checkers c
    WHERE c.spec ->> 'type' = 'utilization'
        AND NOT EXISTS (
            SELECT 1 FROM public.metric_presets p
            WHERE p.id::text = c.spec #>> '{utilization,threshold,preset_id}'
        )
    ORDER BY c.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the idle checker % (name %) names the metric preset %, which does not exist', bad.id, bad.name, bad.preset_id;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.idle_checkers
    ADD COLUMN type character varying(64),
    ADD COLUMN settings jsonb,
    ADD COLUMN metric_preset_id uuid;

UPDATE public.idle_checkers c
SET type = c.spec ->> 'type',
    metric_preset_id = CASE WHEN c.spec ->> 'type' = 'utilization' THEN (c.spec #>> '{utilization,threshold,preset_id}')::uuid END,
    settings = CASE c.spec ->> 'type'
        WHEN 'session_lifetime' THEN COALESCE(c.spec -> 'session_lifetime', '{}'::jsonb)
        WHEN 'network_timeout' THEN COALESCE(c.spec -> 'network', '{}'::jsonb)
        WHEN 'utilization' THEN jsonb_strip_nulls(jsonb_build_object(
            'max_underutilized_duration_seconds', c.spec #> '{utilization,max_underutilized_duration_seconds}',
            'threshold', c.spec #> '{utilization,threshold,threshold}',
            'filter_labels', COALESCE(c.spec #> '{utilization,threshold,filter_labels}', '[]'::jsonb),
            'group_labels', COALESCE(c.spec #> '{utilization,threshold,group_labels}', '["session_id"]'::jsonb)))
        ELSE '{}'::jsonb END,
    target_session_types = ARRAY(SELECT lower(t) FROM unnest(c.target_session_types) AS t);

ALTER TABLE public.idle_checkers
    DROP COLUMN checker_type,
    DROP COLUMN spec,
    ALTER COLUMN type SET NOT NULL,
    ALTER COLUMN settings SET NOT NULL,
    ADD CONSTRAINT fk_idle_checkers_metric_preset_id_metric_presets FOREIGN KEY (metric_preset_id) REFERENCES public.metric_presets(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_idle_checkers_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    ADD CONSTRAINT ck_idle_checkers_settings_size CHECK (octet_length(settings::text) <= 8192),
    ADD CONSTRAINT ck_idle_checkers_utilization_preset CHECK ((type = 'utilization') = (metric_preset_id IS NOT NULL));

CREATE INDEX ix_idle_checkers_settings ON public.idle_checkers USING gin (settings jsonb_path_ops);
CREATE INDEX ix_idle_checkers_metric_preset_id ON public.idle_checkers USING btree (metric_preset_id) WHERE metric_preset_id IS NOT NULL;

-- The bindings: a binding whose scope has no node in the permission graph is deleted.
-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM public.idle_checker_bindings b
    WHERE NOT EXISTS (
        SELECT 1 FROM public.virtual_entities ve WHERE ve.entity_type = b.scope_type AND ve.entity_id = b.scope_id
    );
    GET DIAGNOSTICS removed = ROW_COUNT;
    IF removed > 0 THEN
        RAISE NOTICE 'deleted % idle checker bindings whose scope has no node', removed;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.idle_checker_bindings
    DROP CONSTRAINT pk_idle_checker_bindings,
    DROP CONSTRAINT uq_idle_checker_bindings_checker_scope,
    DROP COLUMN id,
    ALTER COLUMN scope_type TYPE character varying(32),
    ADD CONSTRAINT pk_idle_checker_bindings PRIMARY KEY (idle_checker_id, scope_type, scope_id),
    ADD CONSTRAINT fk_idle_checker_bindings_scope_virtual_entities FOREIGN KEY (scope_type, scope_id) REFERENCES public.virtual_entities(entity_type, entity_id) ON DELETE CASCADE,
    ADD CONSTRAINT ck_idle_checker_bindings_scope_type CHECK (scope_type IN ('domain', 'project', 'resource_group', 'user'));

ALTER TABLE public.session_idle_checks ALTER COLUMN last_message DROP NOT NULL;

CREATE INDEX ix_session_idle_checks_idle_checker_id ON public.session_idle_checks USING btree (idle_checker_id);
CREATE INDEX ix_session_idle_checks_idle_expired ON public.session_idle_checks USING btree (session_id) WHERE last_status = 'idle_expired';

-- The session lifetime of a keypair resource policy becomes a session_lifetime checker, enabled for the users
-- whose default keypair has the policy (main read the policy of the default keypair only). The idle timeout becomes a network_timeout checker bound disabled: main applied it
-- only when the server setting idle.enabled was on, which a migration cannot read.
-- +goose StatementBegin
DO $$
DECLARE
    lifetime_checkers bigint;
    timeout_checkers bigint;
    lifetime_bindings bigint;
    timeout_bindings bigint;
    unlimited bigint;
BEGIN
    -- main takes an idle_timeout of 2147483647 seconds or more as no limit.
    SELECT count(*) INTO unlimited FROM public.keypair_resource_policies p WHERE p.idle_timeout >= 2147483647;
    IF unlimited > 0 THEN
        RAISE NOTICE '% keypair resource policies have an idle_timeout of 2147483647 seconds or more, which main takes as no limit: no network_timeout checker is made for them', unlimited;
    END IF;

    INSERT INTO public.idle_checkers (name, type, settings, target_session_types, initial_grace_period_seconds)
    SELECT 'migrated-session-lifetime-' || v.seconds, 'session_lifetime',
        jsonb_build_object('max_lifetime_seconds', v.seconds), ARRAY['interactive', 'batch', 'system'], 0
    FROM (SELECT DISTINCT p.max_session_lifetime AS seconds FROM public.keypair_resource_policies p WHERE p.max_session_lifetime > 0) v;
    GET DIAGNOSTICS lifetime_checkers = ROW_COUNT;

    INSERT INTO public.idle_checkers (name, type, settings, target_session_types, initial_grace_period_seconds)
    SELECT 'migrated-network-timeout-' || v.seconds, 'network_timeout',
        jsonb_build_object('max_network_inactivity_seconds', v.seconds), ARRAY['interactive', 'batch', 'system'], 0
    FROM (SELECT DISTINCT p.idle_timeout AS seconds FROM public.keypair_resource_policies p WHERE p.idle_timeout > 0 AND p.idle_timeout < 2147483647) v;
    GET DIAGNOSTICS timeout_checkers = ROW_COUNT;

    INSERT INTO public.idle_checker_bindings (scope_type, scope_id, idle_checker_id, enabled)
    SELECT DISTINCT 'user', k."user", c.id, true
    FROM public.keypairs k
    JOIN public.keypair_resource_policies p ON p.name = k.resource_policy
    JOIN public.idle_checkers c ON c.name = 'migrated-session-lifetime-' || p.max_session_lifetime
    JOIN public.virtual_entities ve ON ve.entity_type = 'user' AND ve.entity_id = k."user"
    WHERE k.is_default AND p.max_session_lifetime > 0
    ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS lifetime_bindings = ROW_COUNT;

    INSERT INTO public.idle_checker_bindings (scope_type, scope_id, idle_checker_id, enabled)
    SELECT DISTINCT 'user', k."user", c.id, false
    FROM public.keypairs k
    JOIN public.keypair_resource_policies p ON p.name = k.resource_policy
    JOIN public.idle_checkers c ON c.name = 'migrated-network-timeout-' || p.idle_timeout
    JOIN public.virtual_entities ve ON ve.entity_type = 'user' AND ve.entity_id = k."user"
    WHERE k.is_default AND p.idle_timeout > 0 AND p.idle_timeout < 2147483647
    ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS timeout_bindings = ROW_COUNT;

    RAISE NOTICE 'created % session_lifetime and % network_timeout idle checkers, % and % bindings', lifetime_checkers, timeout_checkers, lifetime_bindings, timeout_bindings;
END
$$;
-- +goose StatementEnd

-- The graph: the checker is an entity of the global scope, and a binding is a relation the scope
-- governs under READ (1) and the checker holds READ on.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'idle_checker', c.id FROM public.idle_checkers c
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false FROM public.virtual_entities ve WHERE ve.entity_type = 'idle_checker'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL FROM public.virtual_entities ve WHERE ve.entity_type = 'idle_checker'
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE ve.entity_type = 'idle_checker'
ON CONFLICT (virtual_entity_id, member_entity_id) DO UPDATE SET capped = false;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
JOIN public.global_entities ge ON ge.name = 'global'
JOIN public.virtual_entities g ON g.entity_type = 'global' AND g.entity_id = ge.id
WHERE ve.entity_type = 'idle_checker'
ON CONFLICT DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT DISTINCT node.id, scope.id, 1
FROM public.idle_checker_bindings b
JOIN public.virtual_entities node ON node.entity_type = 'idle_checker' AND node.entity_id = b.idle_checker_id
JOIN public.virtual_entities scope ON scope.entity_type = b.scope_type AND scope.entity_id = b.scope_id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT DISTINCT node.id, scope.id, true
FROM public.idle_checker_bindings b
JOIN public.virtual_entities node ON node.entity_type = 'idle_checker' AND node.entity_id = b.idle_checker_id
JOIN public.virtual_entities scope ON scope.entity_type = b.scope_type AND scope.entity_id = b.scope_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.entity_membership_caps (membership_id, permission, all_fields)
SELECT DISTINCT m.id, 1, true
FROM public.idle_checker_bindings b
JOIN public.virtual_entities node ON node.entity_type = 'idle_checker' AND node.entity_id = b.idle_checker_id
JOIN public.virtual_entities scope ON scope.entity_type = b.scope_type AND scope.entity_id = b.scope_id
JOIN public.entity_memberships m ON m.virtual_entity_id = node.id AND m.member_entity_id = scope.id
WHERE m.capped
ON CONFLICT (membership_id, permission) DO UPDATE SET all_fields = true;
