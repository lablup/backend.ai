-- BEP-1092: an ingress is the entity that opens one app of a session or a deployment. Each
-- ingress backend gets one, created in the project and the user of its target, and refers to it.
-- The ids, addresses, names, ports, tokens and logins stay as they are.
--
-- It stops on a row of the type `ingress` that an old manager wrote after `0131` renamed the
-- type, in any table that keeps an entity type or the kind of an entity extension, and on a backend whose target row or project or user node
-- is missing.
--
-- Stop the manager and the worker: an old one creates a backend with no ingress and its purge of
-- a deployment or a session with one fails.

-- +goose Up

CREATE TEMPORARY TABLE pg_temp.ingress_targets ON COMMIT DROP AS
SELECT b.id AS backend_id, b.entity_type, b.entity_id, public.uuid_generate_v7() AS ingress_id,
    COALESCE(d.project_id, s.project_id) AS project_id, COALESCE(d.owner_id, s.user_id) AS user_id,
    d.id IS NULL AND s.id IS NULL AS no_target
FROM public.ingress_backends b
LEFT JOIN public.deployments d ON b.entity_type = 'deployment' AND d.id = b.entity_id
LEFT JOIN public.sessions s ON b.entity_type = 'session' AND s.id = b.entity_id;

-- +goose StatementBegin
DO $$
DECLARE
    named text;
    broken text;
BEGIN
    SELECT pg_catalog.string_agg(t.name, ', ') INTO named
    FROM (
        SELECT 'virtual_entities' AS name
            WHERE EXISTS (SELECT 1 FROM public.virtual_entities WHERE entity_type = 'ingress')
        UNION ALL SELECT 'permissions'
            WHERE EXISTS (SELECT 1 FROM public.permissions WHERE entity_type = 'ingress')
        UNION ALL SELECT 'role_permission_presets'
            WHERE EXISTS (SELECT 1 FROM public.role_permission_presets WHERE entity_type = 'ingress')
        UNION ALL SELECT 'roles'
            WHERE EXISTS (SELECT 1 FROM public.roles WHERE scope_type = 'ingress')
        UNION ALL SELECT 'role_presets'
            WHERE EXISTS (SELECT 1 FROM public.role_presets WHERE scope_type = 'ingress')
        UNION ALL SELECT 'entity_shares'
            WHERE EXISTS (SELECT 1 FROM public.entity_shares WHERE target_entity_type = 'ingress' OR recipient_entity_type = 'ingress')
        UNION ALL SELECT 'entity_labels'
            WHERE EXISTS (SELECT 1 FROM public.entity_labels WHERE entity_type = 'ingress')
        UNION ALL SELECT 'entity_fields'
            WHERE EXISTS (SELECT 1 FROM public.entity_fields WHERE entity_type = 'ingress')
        UNION ALL SELECT 'entity_extensions'
            WHERE EXISTS (SELECT 1 FROM public.entity_extensions WHERE kind = 'ingress')
        UNION ALL SELECT 'audit_logs'
            WHERE EXISTS (SELECT 1 FROM public.audit_logs WHERE entity_type = 'ingress')
        UNION ALL SELECT 'audit_log_scopes'
            WHERE EXISTS (SELECT 1 FROM public.audit_log_scopes WHERE scope_type = 'ingress')
        UNION ALL SELECT 'transition_history'
            WHERE EXISTS (SELECT 1 FROM public.transition_history WHERE target_type = 'ingress')
        UNION ALL SELECT 'runtime_objects'
            WHERE EXISTS (SELECT 1 FROM public.runtime_objects WHERE target_type = 'ingress')
        UNION ALL SELECT 'runtime_observations'
            WHERE EXISTS (SELECT 1 FROM public.runtime_observations WHERE target_type = 'ingress')
        UNION ALL SELECT 'notification_deliveries'
            WHERE EXISTS (SELECT 1 FROM public.notification_deliveries WHERE target_type = 'ingress')
    ) t;
    IF named IS NOT NULL THEN
        RAISE EXCEPTION 'rows of the old type ingress are left, move them to ingress_gateway: %', named;
    END IF;

    SELECT pg_catalog.string_agg(t.entity_type || ' ' || t.entity_id, ', ' ORDER BY t.entity_id) INTO broken
    FROM pg_temp.ingress_targets t
    WHERE t.no_target
        OR NOT EXISTS (SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = 'project' AND v.entity_id = t.project_id)
        OR (t.user_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.virtual_entities v WHERE v.entity_type = 'user' AND v.entity_id = t.user_id));
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'targets of ingress backends with no row, project node or user node: %', broken;
    END IF;
END
$$;
-- +goose StatementEnd

CREATE TABLE public.ingresses (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    entity_type character varying(32) NOT NULL,
    entity_id uuid NOT NULL,
    desired_state character varying(16),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_ingresses PRIMARY KEY (id),
    CONSTRAINT uq_ingresses_id_entity UNIQUE (id, entity_type, entity_id),
    CONSTRAINT fk_ingresses_virtual_entities FOREIGN KEY (entity_type, entity_id) REFERENCES public.virtual_entities(entity_type, entity_id),
    CONSTRAINT ck_ingresses_entity_type CHECK (entity_type IN ('session', 'deployment')),
    CONSTRAINT ck_ingresses_desired_state CHECK (desired_state = 'purged')
);

CREATE INDEX ix_ingresses_entity ON public.ingresses (entity_type, entity_id);

ALTER TABLE public.ingress_backends ADD COLUMN ingress_id uuid;

INSERT INTO public.ingresses (id, entity_type, entity_id)
SELECT ingress_id, entity_type, entity_id FROM pg_temp.ingress_targets;

UPDATE public.ingress_backends b SET ingress_id = t.ingress_id
FROM pg_temp.ingress_targets t
WHERE b.id = t.backend_id;

-- The node of each ingress, which owns and governs itself, and the project and the user of its
-- target, which own and govern it, as the API makes them.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'ingress', ingress_id FROM pg_temp.ingress_targets;

CREATE TEMPORARY TABLE pg_temp.ingress_holders ON COMMIT DROP AS
SELECT n.id AS node, n.id AS holder
FROM pg_temp.ingress_targets t
JOIN public.virtual_entities n ON n.entity_type = 'ingress' AND n.entity_id = t.ingress_id
UNION ALL
SELECT n.id, h.id
FROM pg_temp.ingress_targets t
JOIN public.virtual_entities n ON n.entity_type = 'ingress' AND n.entity_id = t.ingress_id
JOIN public.virtual_entities h
    ON (h.entity_type = 'project' AND h.entity_id = t.project_id) OR (h.entity_type = 'user' AND h.entity_id = t.user_id);

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT holder, node, false FROM pg_temp.ingress_holders;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT node, holder, NULL FROM pg_temp.ingress_holders;

ALTER TABLE public.ingress_backends
    ALTER COLUMN ingress_id SET NOT NULL,
    ADD CONSTRAINT uq_ingress_backends_ingress_id UNIQUE (ingress_id),
    ADD CONSTRAINT fk_ingress_backends_ingresses FOREIGN KEY (ingress_id, entity_type, entity_id)
        REFERENCES public.ingresses(id, entity_type, entity_id) ON DELETE CASCADE;

-- +goose StatementBegin
DO $$
DECLARE
    made bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO made FROM pg_temp.ingress_targets;
    IF made > 0 THEN
        RAISE NOTICE 'added the ingress of % ingress backends', made;
    END IF;
END
$$;
-- +goose StatementEnd
