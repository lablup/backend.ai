-- The resource policy: the three policy tables of main (keypair, user, project) and the limits of
-- the domain and the project become one table, and a user, a project and a domain refer to it by id.
-- The old policy tables, users.resource_policy, keypairs.resource_policy, projects.resource_policy
-- and the total_resource_slots of domains and projects stay: the migrations of the other
-- entities read them and the last migration of the series drops them.

-- +goose Up

CREATE TABLE public.resource_policies (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(256) NOT NULL,
    is_user_default boolean DEFAULT false NOT NULL,
    is_project_default boolean DEFAULT false NOT NULL,
    default_for_unspecified character varying(16) NOT NULL,
    has_pending_resource_limit boolean DEFAULT false NOT NULL,
    max_concurrent_sessions integer,
    max_concurrent_sftp_sessions integer,
    max_containers_per_session integer,
    max_pending_session_count integer,
    max_tier integer,
    allow_sudo boolean,
    container_uid_min integer,
    container_uid_max integer,
    max_session_count_per_model_session integer,
    max_customized_image_count integer,
    max_concurrent_logins integer,
    max_network_count integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_resource_policies PRIMARY KEY (id),
    CONSTRAINT uq_resource_policies_name UNIQUE (name),
    CONSTRAINT ck_resource_policies_default_for_unspecified CHECK (default_for_unspecified IN ('LIMITED', 'UNLIMITED')),
    CONSTRAINT ck_resource_policies_max_concurrent_sessions CHECK (max_concurrent_sessions >= 0),
    CONSTRAINT ck_resource_policies_max_concurrent_sftp_sessions CHECK (max_concurrent_sftp_sessions >= 0),
    CONSTRAINT ck_resource_policies_max_containers_per_session CHECK (max_containers_per_session >= 0),
    CONSTRAINT ck_resource_policies_max_pending_session_count CHECK (max_pending_session_count >= 0),
    CONSTRAINT ck_resource_policies_max_tier CHECK (max_tier >= 0 AND max_tier <= 100),
    CONSTRAINT ck_resource_policies_container_uid_range CHECK (container_uid_min <= container_uid_max),
    CONSTRAINT ck_resource_policies_max_session_count_per_model_session CHECK (max_session_count_per_model_session >= 0),
    CONSTRAINT ck_resource_policies_max_customized_image_count CHECK (max_customized_image_count >= 0),
    CONSTRAINT ck_resource_policies_max_concurrent_logins CHECK (max_concurrent_logins >= 0)
);

CREATE UNIQUE INDEX uq_resource_policies_is_user_default ON public.resource_policies USING btree (is_user_default) WHERE is_user_default;
CREATE UNIQUE INDEX uq_resource_policies_is_project_default ON public.resource_policies USING btree (is_project_default) WHERE is_project_default;

CREATE TABLE public.resource_policy_slots (
    resource_policy_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    limit_type character varying(16) NOT NULL,
    quantity numeric(24,6),
    CONSTRAINT pk_resource_policy_slots PRIMARY KEY (resource_policy_id, resource_slot_type_id, limit_type),
    CONSTRAINT fk_resource_policy_slots_resource_policy_id_resource_policies FOREIGN KEY (resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE CASCADE,
    CONSTRAINT fk_resource_policy_slots_slot_type FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT,
    CONSTRAINT ck_resource_policy_slots_limit_type CHECK (limit_type IN ('total', 'pending'))
);

CREATE INDEX ix_resource_policy_slots_resource_slot_type_id ON public.resource_policy_slots USING btree (resource_slot_type_id);

CREATE TABLE public.user_resource_group_assignments (
    user_id uuid NOT NULL,
    resource_group_id uuid NOT NULL,
    resource_policy_id uuid,
    session_profile_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_user_resource_group_assignments PRIMARY KEY (user_id, resource_group_id),
    CONSTRAINT fk_user_resource_group_assignments_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT fk_user_resource_group_assignments_resource_group_id FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_user_resource_group_assignments_resource_policy_id FOREIGN KEY (resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE RESTRICT,
    CONSTRAINT fk_user_resource_group_assignments_session_profile_id FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE RESTRICT,
    CONSTRAINT ck_user_resource_group_assignments_policy_or_profile CHECK (resource_policy_id IS NOT NULL OR session_profile_id IS NOT NULL)
);

CREATE INDEX ix_user_resource_group_assignments_resource_group_id ON public.user_resource_group_assignments USING btree (resource_group_id);
CREATE INDEX ix_user_resource_group_assignments_resource_policy_id ON public.user_resource_group_assignments USING btree (resource_policy_id);
CREATE INDEX ix_user_resource_group_assignments_session_profile_id ON public.user_resource_group_assignments USING btree (session_profile_id);

CREATE TABLE public.project_resource_group_assignments (
    project_id uuid NOT NULL,
    resource_group_id uuid NOT NULL,
    resource_policy_id uuid,
    session_profile_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_project_resource_group_assignments PRIMARY KEY (project_id, resource_group_id),
    CONSTRAINT fk_project_resource_group_assignments_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE,
    CONSTRAINT fk_project_resource_group_assignments_resource_group_id FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_project_resource_group_assignments_resource_policy_id FOREIGN KEY (resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE RESTRICT,
    CONSTRAINT fk_project_resource_group_assignments_session_profile_id FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE RESTRICT,
    CONSTRAINT ck_project_resource_group_assignments_policy_or_profile CHECK (resource_policy_id IS NOT NULL OR session_profile_id IS NOT NULL)
);

CREATE INDEX ix_project_resource_group_assignments_resource_group_id ON public.project_resource_group_assignments USING btree (resource_group_id);
CREATE INDEX ix_project_resource_group_assignments_resource_policy_id ON public.project_resource_group_assignments USING btree (resource_policy_id);
CREATE INDEX ix_project_resource_group_assignments_session_profile_id ON public.project_resource_group_assignments USING btree (session_profile_id);

CREATE TABLE public.domain_resource_group_assignments (
    domain_id uuid NOT NULL,
    resource_group_id uuid NOT NULL,
    resource_policy_id uuid,
    session_profile_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_domain_resource_group_assignments PRIMARY KEY (domain_id, resource_group_id),
    CONSTRAINT fk_domain_resource_group_assignments_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE CASCADE,
    CONSTRAINT fk_domain_resource_group_assignments_resource_group_id FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_domain_resource_group_assignments_resource_policy_id FOREIGN KEY (resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE RESTRICT,
    CONSTRAINT fk_domain_resource_group_assignments_session_profile_id FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE RESTRICT,
    CONSTRAINT ck_domain_resource_group_assignments_policy_or_profile CHECK (resource_policy_id IS NOT NULL OR session_profile_id IS NOT NULL)
);

CREATE INDEX ix_domain_resource_group_assignments_resource_group_id ON public.domain_resource_group_assignments USING btree (resource_group_id);
CREATE INDEX ix_domain_resource_group_assignments_resource_policy_id ON public.domain_resource_group_assignments USING btree (resource_policy_id);
CREATE INDEX ix_domain_resource_group_assignments_session_profile_id ON public.domain_resource_group_assignments USING btree (session_profile_id);

ALTER TABLE public.users ADD COLUMN resource_policy_id uuid;
ALTER TABLE public.projects ADD COLUMN resource_policy_id uuid;
ALTER TABLE public.domains ADD COLUMN resource_policy_id uuid;

-- The old entity of a policy and the policies it became. The graph migration of the series reads
-- it and drops it.
CREATE TABLE public.resource_policy_migration_map (
    old_entity_type character varying(32) NOT NULL,
    old_entity_id uuid NOT NULL,
    resource_policy_id uuid NOT NULL,
    CONSTRAINT pk_resource_policy_migration_map PRIMARY KEY (old_entity_type, old_entity_id, resource_policy_id)
);

-- The helpers of the conversion: the slot type of a name, the slots of a JSON value, and the
-- quantity of a JSON value.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.slot_type_id(owner text, slot text) RETURNS uuid
LANGUAGE plpgsql AS $$
DECLARE
    found_id uuid;
BEGIN
    SELECT id INTO found_id FROM public.resource_slot_types WHERE slot_name = slot;
    IF found_id IS NULL THEN
        RAISE EXCEPTION '% has the slot %, which resource_slot_types does not have', owner, slot;
    END IF;
    RETURN found_id;
END
$$;
-- +goose StatementEnd

-- A JSON null or a value that is not an object holds no slot, and a slot of a null value is skipped:
-- main drops it and applies default_for_unspecified.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.slots_of(v jsonb) RETURNS jsonb
LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN jsonb_typeof(v) = 'object' THEN jsonb_strip_nulls(v) ELSE '{}'::jsonb END
$$;
-- +goose StatementEnd

-- The quantity of a slot: a number, a size with a unit as BinarySize reads it, or NULL for Infinity
-- and for 9223372036854775807 (the capacity sentinel of main).
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.slot_quantity(owner text, slot text, v jsonb) RETURNS numeric
LANGUAGE plpgsql AS $$
DECLARE
    t text := lower(replace(btrim(v #>> '{}'), '_', ''));
    m text[];
    n numeric;
BEGIN
    IF t IN ('inf', 'infinite', 'infinity') THEN
        RETURN NULL;
    END IF;
    m := regexp_match(t, '^([0-9]+(?:\.[0-9]+)?)([kmgtpe])(?:i?b)?$');
    IF m IS NOT NULL THEN
        n := m[1]::numeric * power(1024::numeric, strpos('kmgtpe', m[2]));
    ELSIF t ~ '^[0-9]+(\.[0-9]+)?$' THEN
        n := t::numeric;
    ELSE
        RAISE EXCEPTION '% has the slot % with the value %, want a number, a size with a unit or Infinity', owner, slot, v #>> '{}';
    END IF;
    IF n = 9223372036854775807 THEN
        RETURN NULL;
    END IF;
    IF n >= 1000000000000000000 THEN
        RAISE EXCEPTION '% has the slot % with the value %, which is too large to store', owner, slot, v #>> '{}';
    END IF;
    RETURN n;
END
$$;
-- +goose StatementEnd

-- The keypair policy of a user: the policy of the keypair that comes first (is_default, then an
-- active keypair, then created_at and access_key) and the policy that is_default marks when the
-- user has no keypair.
CREATE TEMPORARY TABLE pg_temp.user_policy_source (
    user_id uuid NOT NULL,
    username text NOT NULL,
    keypair_policy text,
    user_policy text NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.user_policy_source (user_id, username, keypair_policy, user_policy)
SELECT u.id, u.username, COALESCE(k.resource_policy, d.name), u.resource_policy
FROM public.users u
LEFT JOIN LATERAL (
    SELECT kp.resource_policy FROM public.keypairs kp WHERE kp."user" = u.id
    ORDER BY kp.is_default DESC, kp.is_active DESC, kp.created_at, kp.access_key
    LIMIT 1
) k ON true
LEFT JOIN LATERAL (
    SELECT p.name FROM public.keypair_resource_policies p WHERE p.is_default LIMIT 1
) d ON true;

-- +goose StatementBegin
DO $$
DECLARE
    names text;
BEGIN
    SELECT string_agg(username, ', ' ORDER BY username) INTO names FROM pg_temp.user_policy_source WHERE keypair_policy IS NULL;
    IF names IS NOT NULL THEN
        RAISE EXCEPTION 'no keypair resource policy for the users %: they have no keypair and no keypair resource policy is the default', names;
    END IF;
END
$$;
-- +goose StatementEnd

-- One policy for each combination: a user policy that the users of a keypair policy have, a
-- project policy with the slots of a project, the slots of the domains. The id is made here so the
-- rows that refer to a policy find it.
CREATE TEMPORARY TABLE pg_temp.policy_combo (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    kind text NOT NULL,
    keypair_policy text,
    user_policy text,
    project_policy text,
    slots jsonb,
    name text NOT NULL
) ON COMMIT DROP;

-- The combination of the default keypair policy and the user policy named default exists even
-- when no user has it. A keypair policy that no user has is made alone.
INSERT INTO pg_temp.policy_combo (kind, keypair_policy, user_policy, name)
SELECT 'user', c.keypair_policy, c.user_policy,
       CASE WHEN count(*) OVER (PARTITION BY c.keypair_policy) = 1 THEN c.keypair_policy
            ELSE c.keypair_policy || '-' || c.user_policy END
FROM (
    SELECT DISTINCT s.keypair_policy, s.user_policy FROM pg_temp.user_policy_source s
    UNION
    SELECT p.name, 'default' FROM public.keypair_resource_policies p
    WHERE p.is_default AND EXISTS (SELECT 1 FROM public.user_resource_policies WHERE name = 'default')
    UNION
    SELECT p.name, NULL::text FROM public.keypair_resource_policies p
    WHERE NOT EXISTS (SELECT 1 FROM pg_temp.user_policy_source s WHERE s.keypair_policy = p.name)
      AND NOT (p.is_default AND EXISTS (SELECT 1 FROM public.user_resource_policies WHERE name = 'default'))
) c;

INSERT INTO pg_temp.policy_combo (kind, project_policy, slots, name)
SELECT 'project', c.project_policy, c.slots,
       CASE WHEN count(*) OVER (PARTITION BY c.project_policy) = 1 THEN 'project-' || c.project_policy
            ELSE 'project-' || c.project_policy || '-' || row_number() OVER (PARTITION BY c.project_policy ORDER BY c.slots::text) END
FROM (
    SELECT DISTINCT p.resource_policy AS project_policy, pg_temp.slots_of(p.total_resource_slots) AS slots FROM public.projects p
    UNION
    SELECT 'default', '{}'::jsonb WHERE EXISTS (SELECT 1 FROM public.project_resource_policies WHERE name = 'default')
) c;

INSERT INTO pg_temp.policy_combo (kind, slots, name)
SELECT 'domain', c.slots, 'domain-' || row_number() OVER (ORDER BY c.slots::text)
FROM (SELECT DISTINCT pg_temp.slots_of(d.total_resource_slots) AS slots FROM public.domains d WHERE pg_temp.slots_of(d.total_resource_slots) <> '{}'::jsonb) c;

-- +goose StatementBegin
DO $$
DECLARE
    dup text;
BEGIN
    SELECT name INTO dup FROM pg_temp.policy_combo GROUP BY name HAVING count(*) > 1 ORDER BY name LIMIT 1;
    IF dup IS NOT NULL THEN
        RAISE EXCEPTION 'the resource policy name % is made from more than one policy of main', dup;
    END IF;
    SELECT name INTO dup FROM pg_temp.policy_combo WHERE length(name) > 256 ORDER BY name LIMIT 1;
    IF dup IS NOT NULL THEN
        RAISE EXCEPTION 'the resource policy name % is longer than 256 characters', dup;
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.resource_policies (
    id, name, is_user_default, is_project_default, default_for_unspecified, has_pending_resource_limit,
    max_concurrent_sessions, max_concurrent_sftp_sessions, max_containers_per_session, max_pending_session_count,
    max_tier, max_session_count_per_model_session, max_customized_image_count, max_concurrent_logins,
    max_network_count, created_at, updated_at)
SELECT c.id, c.name,
       c.kind = 'user' AND COALESCE(kp.is_default AND up.name = 'default', false),
       c.kind = 'project' AND c.project_policy = 'default' AND c.slots = '{}'::jsonb,
       CASE WHEN c.kind = 'user' THEN kp.default_for_unspecified::text ELSE 'UNLIMITED' END,
       COALESCE(c.kind = 'user' AND jsonb_typeof(kp.max_pending_session_resource_slots) = 'object', false),
       CASE WHEN kp.max_concurrent_sessions > 0 THEN kp.max_concurrent_sessions END,
       CASE WHEN kp.max_concurrent_sftp_sessions > 0 THEN kp.max_concurrent_sftp_sessions END,
       CASE WHEN kp.max_containers_per_session > 0 THEN kp.max_containers_per_session END,
       CASE WHEN kp.max_pending_session_count > 0 THEN kp.max_pending_session_count END,
       kp.max_priority,
       CASE WHEN up.max_session_count_per_model_session IS NOT NULL THEN GREATEST(up.max_session_count_per_model_session, 0) END,
       CASE WHEN up.max_customized_image_count IS NOT NULL THEN GREATEST(up.max_customized_image_count, 0) END,
       CASE WHEN up.max_concurrent_logins IS NOT NULL THEN GREATEST(up.max_concurrent_logins, 0) END,
       CASE WHEN pp.max_network_count >= 0 THEN pp.max_network_count END,
       COALESCE(kp.created_at, pp.created_at, now()),
       now()
FROM pg_temp.policy_combo c
LEFT JOIN public.keypair_resource_policies kp ON c.kind = 'user' AND kp.name = c.keypair_policy
LEFT JOIN public.user_resource_policies up ON c.kind = 'user' AND up.name = c.user_policy
LEFT JOIN public.project_resource_policies pp ON c.kind = 'project' AND pp.name = c.project_policy;

INSERT INTO public.resource_policy_slots (resource_policy_id, resource_slot_type_id, limit_type, quantity)
SELECT s.policy_id,
       pg_temp.slot_type_id(s.owner, e.key),
       s.limit_type,
       pg_temp.slot_quantity(s.owner, e.key, e.value)
FROM (
    SELECT c.id AS policy_id, 'keypair resource policy ' || kp.name AS owner, 'total' AS limit_type, pg_temp.slots_of(kp.total_resource_slots) AS slots
    FROM pg_temp.policy_combo c JOIN public.keypair_resource_policies kp ON c.kind = 'user' AND kp.name = c.keypair_policy
    UNION ALL
    SELECT c.id, 'keypair resource policy ' || kp.name || ' (pending)', 'pending', pg_temp.slots_of(kp.max_pending_session_resource_slots)
    FROM pg_temp.policy_combo c JOIN public.keypair_resource_policies kp ON c.kind = 'user' AND kp.name = c.keypair_policy
    WHERE jsonb_typeof(kp.max_pending_session_resource_slots) = 'object'
    UNION ALL
    SELECT c.id, 'the total_resource_slots of ' || c.kind || 's that became ' || c.name, 'total', c.slots
    FROM pg_temp.policy_combo c WHERE c.kind IN ('project', 'domain')
) s
CROSS JOIN LATERAL jsonb_each(s.slots) e;

-- The old policies and the policies that they became.
INSERT INTO public.resource_policy_migration_map (old_entity_type, old_entity_id, resource_policy_id)
SELECT 'keypair_resource_policy', kp.uuid, c.id
FROM pg_temp.policy_combo c JOIN public.keypair_resource_policies kp ON c.kind = 'user' AND kp.name = c.keypair_policy
UNION
SELECT 'user_resource_policy', up.uuid, c.id
FROM pg_temp.policy_combo c JOIN public.user_resource_policies up ON c.kind = 'user' AND up.name = c.user_policy
UNION
SELECT 'project_resource_policy', pp.uuid, c.id
FROM pg_temp.policy_combo c JOIN public.project_resource_policies pp ON c.kind = 'project' AND pp.name = c.project_policy;

UPDATE public.users u
SET resource_policy_id = c.id
FROM pg_temp.user_policy_source s
JOIN pg_temp.policy_combo c ON c.kind = 'user' AND c.keypair_policy = s.keypair_policy AND c.user_policy IS NOT DISTINCT FROM s.user_policy
WHERE s.user_id = u.id;

UPDATE public.projects p
SET resource_policy_id = c.id
FROM pg_temp.policy_combo c
WHERE c.kind = 'project' AND c.project_policy = p.resource_policy AND c.slots = pg_temp.slots_of(p.total_resource_slots);

UPDATE public.domains d
SET resource_policy_id = c.id
FROM pg_temp.policy_combo c
WHERE c.kind = 'domain' AND c.slots = pg_temp.slots_of(d.total_resource_slots);

ALTER TABLE public.users
    ALTER COLUMN resource_policy_id SET NOT NULL,
    ADD CONSTRAINT fk_users_resource_policy_id_resource_policies FOREIGN KEY (resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE RESTRICT;
ALTER TABLE public.projects
    ADD CONSTRAINT fk_projects_resource_policy_id_resource_policies FOREIGN KEY (resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE RESTRICT;
ALTER TABLE public.domains
    ADD CONSTRAINT fk_domains_resource_policy_id_resource_policies FOREIGN KEY (resource_policy_id) REFERENCES public.resource_policies(id) ON DELETE RESTRICT;

CREATE INDEX ix_users_resource_policy_id ON public.users USING btree (resource_policy_id);
CREATE INDEX ix_projects_resource_policy_id ON public.projects USING btree (resource_policy_id);
CREATE INDEX ix_domains_resource_policy_id ON public.domains USING btree (resource_policy_id);

DROP FUNCTION pg_temp.slot_quantity(text, text, jsonb);
DROP FUNCTION pg_temp.slots_of(jsonb);
DROP FUNCTION pg_temp.slot_type_id(text, text);
