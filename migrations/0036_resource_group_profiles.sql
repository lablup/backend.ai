-- The settings of a resource group move to a scheduling profile (the scheduler, the preemption, the
-- fair share and the deployment settings) and a session profile (the defaults of a session and its
-- kernels). Each resource group gets a scheduling profile of its own, named after it. The users
-- that run sessions with sudo, a container uid or main gid, or extra groups get a session profile, and the users, projects
-- and domains take a profile id. users.sudo_session_enabled, users.container_gids, users.container_uid and users.container_main_gid stay for the
-- migration of the users.

-- +goose Up

ALTER TABLE public.users ADD COLUMN session_profile_id uuid;
ALTER TABLE public.projects ADD COLUMN session_profile_id uuid;
ALTER TABLE public.domains ADD COLUMN session_profile_id uuid;
ALTER TABLE public.resource_groups
    ADD COLUMN scheduling_profile_id uuid,
    ADD COLUMN session_profile_id uuid,
    ADD COLUMN allowed_session_types character varying(16)[],
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL;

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

-- A decimal of a JSON value: a number, or a string of a number.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pg_temp.json_numeric(owner text, v jsonb) RETURNS numeric
LANGUAGE plpgsql AS $$
DECLARE
    t text := v #>> '{}';
BEGIN
    IF t IS NULL THEN
        RAISE EXCEPTION '% has no number', owner;
    END IF;
    RETURN t::numeric;
EXCEPTION WHEN invalid_text_representation THEN
    RAISE EXCEPTION '% has % where a number is expected', owner, t;
END
$$;
-- +goose StatementEnd

-- The names of the scheduler and the agent selector, and the preemption values, are the ones main registers.
-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT g.name, g.scheduler INTO bad FROM public.resource_groups g
    WHERE g.scheduler NOT IN ('fifo', 'lifo', 'drf', 'fair-share') ORDER BY g.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'resource group % has the scheduler %, which is not registered', bad.name, bad.scheduler;
    END IF;
    SELECT g.name, g.scheduler_opts ->> 'agent_selection_strategy' AS value INTO bad FROM public.resource_groups g
    WHERE g.scheduler_opts ->> 'agent_selection_strategy' NOT IN ('dispersed', 'concentrated', 'roundrobin', 'legacy')
    ORDER BY g.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'resource group % has the agent selector %, which is not registered', bad.name, bad.value;
    END IF;
    SELECT g.name, g.scheduler_opts -> 'preemption' ->> 'order' AS value INTO bad FROM public.resource_groups g
    WHERE g.scheduler_opts -> 'preemption' ->> 'order' NOT IN ('oldest', 'newest', 'fewest-sessions', 'smallest-resources')
    ORDER BY g.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'resource group % has the preemption order %, which is not registered', bad.name, bad.value;
    END IF;
    SELECT g.name, g.scheduler_opts -> 'preemption' ->> 'mode' AS value INTO bad FROM public.resource_groups g
    WHERE g.scheduler_opts -> 'preemption' ->> 'mode' NOT IN ('terminate', 'reschedule')
    ORDER BY g.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'resource group % has the preemption mode %, which is not registered', bad.name, bad.value;
    END IF;
    SELECT g.name, g.scheduler_opts -> 'preemption' ->> 'victim_scope' AS value INTO bad FROM public.resource_groups g
    WHERE g.scheduler_opts -> 'preemption' ->> 'victim_scope' NOT IN ('user', 'project', 'domain', 'resource-group')
    ORDER BY g.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'resource group % has the preemption victim scope %, which is not registered', bad.name, bad.value;
    END IF;
END
$$;
-- +goose StatementEnd

-- The scheduling profile of each resource group, with the ids made here so the rows that refer
-- to a profile find it. The profile that is_default is the one of the group named default, or a
-- profile of the default values when there is no such group.
CREATE TEMPORARY TABLE pg_temp.group_profile (
    resource_group_id uuid NOT NULL,
    scheduling_profile_id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    session_profile_id uuid
) ON COMMIT DROP;

INSERT INTO pg_temp.group_profile (resource_group_id) SELECT g.id FROM public.resource_groups g;

INSERT INTO public.scheduling_profiles (
    id, name, is_default, scheduler, scheduler_settings, agent_selector, agent_selector_settings,
    pending_timeout_seconds, allow_fractional_resource_fragmentation,
    default_tier, default_priority, default_is_preemptible, default_agent_selection_policy, handler_options,
    deployment_default_agent_selection_policy, deployment_default_deploying_timeout_seconds,
    deployment_route_cleanup_target_statuses,
    preemption_enabled, preemption_order, preemption_mode, preemption_min_runtime_seconds, preemption_victim_scope,
    fair_share_half_life_days, fair_share_lookback_days, fair_share_default_weight)
SELECT p.scheduling_profile_id, g.name, g.name = 'default', g.scheduler,
       COALESCE(g.scheduler_opts -> 'config', '{}'::jsonb),
       COALESCE(g.scheduler_opts ->> 'agent_selection_strategy', 'dispersed'),
       COALESCE(g.scheduler_opts -> 'agent_selector_config', '{}'::jsonb),
       COALESCE((g.scheduler_opts ->> 'pending_timeout')::double precision, 0),
       COALESCE((g.scheduler_opts ->> 'allow_fractional_resource_fragmentation')::boolean, true),
       COALESCE((g.default_session_options ->> 'priority')::integer, 10),
       COALESCE((g.default_session_options ->> 'job_priority')::integer, 0),
       COALESCE((g.default_session_options ->> 'is_preemptible')::boolean, true),
       COALESCE(g.default_session_options ->> 'agent_selection_policy', 'preferred'),
       CASE WHEN g.default_session_options -> 'handler_options' IS NULL THEN '{}'::jsonb
            ELSE jsonb_build_object(
                'default', COALESCE(g.default_session_options -> 'handler_options' -> 'default', '{}'::jsonb),
                'by_handler', COALESCE((
                    SELECT jsonb_object_agg(
                               CASE h.key WHEN 'schedule-sessions' THEN 'schedule' WHEN 'check-precondition' THEN 'prepare'
                                          WHEN 'start-sessions' THEN 'create' WHEN 'terminate-sessions' THEN 'terminate' END,
                               h.value)
                    FROM jsonb_each(CASE WHEN jsonb_typeof(g.default_session_options -> 'handler_options' -> 'by_handler') = 'object' THEN g.default_session_options -> 'handler_options' -> 'by_handler' ELSE '{}'::jsonb END) h
                    WHERE h.key IN ('schedule-sessions', 'check-precondition', 'start-sessions', 'terminate-sessions')
                ), '{}'::jsonb)) END,
       COALESCE(g.default_deployment_options ->> 'agent_selection_policy', 'preferred'),
       COALESCE((g.default_deployment_options -> 'handler_options' -> 'default' ->> 'timeout')::integer, 7200),
       CASE WHEN jsonb_typeof(g.scheduler_opts -> 'route_cleanup_target_statuses') = 'array'
            THEN COALESCE((
                SELECT array_agg(DISTINCT lower(s) ORDER BY lower(s)) FROM jsonb_array_elements_text(g.scheduler_opts -> 'route_cleanup_target_statuses') s
                WHERE lower(s) IN ('not_checked', 'healthy', 'unhealthy', 'degraded')
            ), ARRAY[]::text[])
            ELSE ARRAY['unhealthy']::text[] END::character varying[],
       COALESCE((g.scheduler_opts -> 'preemption' ->> 'enabled')::boolean, false),
       COALESCE(g.scheduler_opts -> 'preemption' ->> 'order', 'oldest'),
       COALESCE(g.scheduler_opts -> 'preemption' ->> 'mode', 'terminate'),
       COALESCE((g.scheduler_opts -> 'preemption' ->> 'preemption_min_runtime')::double precision, 0),
       COALESCE(g.scheduler_opts -> 'preemption' ->> 'victim_scope', 'user'),
       COALESCE((g.fair_share_spec ->> 'half_life_days')::integer, 7),
       COALESCE((g.fair_share_spec ->> 'lookback_days')::integer, 28),
       CASE WHEN g.fair_share_spec ->> 'default_weight' IS NULL THEN 1
            ELSE pg_temp.json_numeric('the default weight in the fair share of resource group ' || g.name, g.fair_share_spec -> 'default_weight') END
FROM public.resource_groups g
JOIN pg_temp.group_profile p ON p.resource_group_id = g.id;

-- The handler settings that the profile does not hold: the handlers other than the four that
-- the schedule, prepare, create and terminate steps map to, the by_handler and max_retry_count
-- of the deployment options, and a deployment timeout of null (no limit), which the profile column
-- cannot hold.
-- +goose StatementBegin
DO $$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT g.name,
               (SELECT count(*) FROM jsonb_object_keys(CASE WHEN jsonb_typeof(g.default_session_options -> 'handler_options' -> 'by_handler') = 'object' THEN g.default_session_options -> 'handler_options' -> 'by_handler' ELSE '{}'::jsonb END) k
                WHERE k NOT IN ('schedule-sessions', 'check-precondition', 'start-sessions', 'terminate-sessions')) AS dropped_handlers,
               (g.default_deployment_options -> 'handler_options' ? 'by_handler'
                OR g.default_deployment_options -> 'handler_options' -> 'default' ? 'max_retry_count') AS dropped_deployment,
               (g.default_deployment_options -> 'handler_options' -> 'default' ? 'timeout'
                AND jsonb_typeof(g.default_deployment_options -> 'handler_options' -> 'default' -> 'timeout') = 'null') AS null_timeout,
               concat_ws(', ',
                   CASE WHEN COALESCE(jsonb_typeof(g.default_session_options -> 'default_failure_policy'), 'null') <> 'null' THEN 'default_failure_policy' END,
                   CASE WHEN COALESCE(jsonb_typeof(g.default_session_options -> 'default_kernel_execution_spec' -> 'starts_at'), 'null') <> 'null' THEN 'starts_at' END) AS dropped_values
        FROM public.resource_groups g ORDER BY g.name
    LOOP
        IF r.dropped_handlers > 0 OR r.dropped_deployment THEN
            RAISE NOTICE 'resource group %: % handler settings of the session options and the deployment handler options are dropped', r.name, r.dropped_handlers;
        END IF;
        IF r.dropped_values <> '' THEN
            RAISE NOTICE 'resource group %: the session options % are dropped, which a session profile has no column for', r.name, r.dropped_values;
        END IF;
        IF r.null_timeout THEN
            RAISE NOTICE 'resource group %: the deployment timeout of null (no limit) becomes 7200 seconds', r.name;
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- A day is the unit of a usage bucket: main writes daily buckets whatever decay_unit_days says.
-- +goose StatementBegin
DO $$
DECLARE
    n bigint;
BEGIN
    SELECT count(*) INTO n FROM public.resource_groups g WHERE g.fair_share_spec ->> 'decay_unit_days' <> '1';
    IF n > 0 THEN
        RAISE NOTICE '% resource groups have a fair share decay_unit_days other than 1: it is not moved', n;
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.scheduling_profiles (name, is_default, scheduler, handler_options)
SELECT 'default', true, 'fifo', '{}'::jsonb
WHERE NOT EXISTS (SELECT 1 FROM public.resource_groups WHERE name = 'default');

-- +goose StatementBegin
DO $$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT g.name AS group_name, 'the default weight' AS what, pg_temp.json_numeric('the default weight in the fair share of resource group ' || g.name, g.fair_share_spec -> 'default_weight') AS w
        FROM public.resource_groups g
        WHERE g.fair_share_spec ->> 'default_weight' IS NOT NULL
        UNION ALL
        SELECT g.name, 'the weight of ' || x.key, pg_temp.json_numeric('the weight of ' || x.key || ' in the fair share of resource group ' || g.name, x.value)
        FROM public.resource_groups g
        CROSS JOIN LATERAL jsonb_each(CASE WHEN jsonb_typeof(g.fair_share_spec -> 'resource_weights') = 'object' THEN jsonb_strip_nulls(g.fair_share_spec -> 'resource_weights') ELSE '{}'::jsonb END) x
    LOOP
        IF r.w <= 0 THEN
            RAISE EXCEPTION '% in the fair share of resource group % is %: it must be greater than 0', r.what, r.group_name, r.w;
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd

INSERT INTO public.scheduling_profile_fair_share_weights (scheduling_profile_id, resource_slot_type_id, weight)
SELECT p.scheduling_profile_id,
       pg_temp.slot_type_id('the fair share weights of resource group ' || g.name, w.key),
       pg_temp.json_numeric('the weight of ' || w.key || ' in the fair share of resource group ' || g.name, w.value)
FROM public.resource_groups g
JOIN pg_temp.group_profile p ON p.resource_group_id = g.id
CROSS JOIN LATERAL jsonb_each(CASE WHEN jsonb_typeof(g.fair_share_spec -> 'resource_weights') = 'object' THEN jsonb_strip_nulls(g.fair_share_spec -> 'resource_weights') ELSE '{}'::jsonb END) w;

-- The session profile of a resource group: the cluster mode, the interpolation and the default
-- kernel. A group whose values are all the defaults of the code has none.
CREATE TEMPORARY TABLE pg_temp.group_session_profile (
    resource_group_id uuid NOT NULL,
    session_profile_id uuid DEFAULT public.uuid_generate_v7() NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.group_session_profile (resource_group_id)
SELECT g.id FROM public.resource_groups g
WHERE COALESCE(g.default_session_options ->> 'cluster_mode', 'single-node') <> 'single-node'
   OR COALESCE(g.default_session_options -> 'interpolation' -> 'delimiters', '[{"start": "${{", "end": "}}"}]'::jsonb)
      <> '[{"start": "${{", "end": "}}"}]'::jsonb
   OR jsonb_typeof(g.default_session_options -> 'default_kernel_execution_spec') = 'object';

UPDATE pg_temp.group_profile p SET session_profile_id = s.session_profile_id
FROM pg_temp.group_session_profile s WHERE s.resource_group_id = p.resource_group_id;

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT g.name, x.i AS value INTO bad
    FROM public.resource_groups g
    JOIN pg_temp.group_session_profile s ON s.resource_group_id = g.id
    CROSS JOIN LATERAL (SELECT g.default_session_options -> 'default_kernel_execution_spec' -> 'resource_input' ->> 'image_id' AS i) x
    WHERE x.i IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.images WHERE id::text = x.i)
    ORDER BY g.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the default kernel of resource group % has the image %, which does not exist', bad.name, bad.value;
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.session_profiles (
    id, name, cluster_mode, interpolation_delimiters, kernel_image_id, kernel_shared_memory,
    kernel_environ, kernel_startup_command, kernel_bootstrap_script, kernel_batch_timeout_seconds)
SELECT s.session_profile_id, g.name,
       g.default_session_options ->> 'cluster_mode',
       g.default_session_options -> 'interpolation' -> 'delimiters',
       (k -> 'resource_input' ->> 'image_id')::uuid,
       CASE WHEN k -> 'resource_input' -> 'resource_opts' -> 'shmem' IS NULL
                 OR jsonb_typeof(k -> 'resource_input' -> 'resource_opts' -> 'shmem') = 'null' THEN NULL
            ELSE pg_temp.json_numeric('the shared memory of the default kernel of resource group ' || g.name,
                                      k -> 'resource_input' -> 'resource_opts' -> 'shmem')::bigint END,
       COALESCE(k -> 'environ', '{}'::jsonb),
       k ->> 'startup_command',
       k ->> 'bootstrap_script',
       (k ->> 'batch_timeout_sec')::integer
FROM public.resource_groups g
JOIN pg_temp.group_session_profile s ON s.resource_group_id = g.id
CROSS JOIN LATERAL (SELECT g.default_session_options -> 'default_kernel_execution_spec' AS k) x;

INSERT INTO public.session_profile_kernel_slots (session_profile_id, resource_slot_type_id, quantity)
SELECT s.session_profile_id,
       pg_temp.slot_type_id('the default kernel of resource group ' || g.name, r ->> 'resource_type'),
       pg_temp.json_numeric('the default kernel of resource group ' || g.name || ' has the slot ' || (r ->> 'resource_type'), r -> 'quantity')
FROM public.resource_groups g
JOIN pg_temp.group_session_profile s ON s.resource_group_id = g.id
CROSS JOIN LATERAL jsonb_array_elements(
    CASE WHEN jsonb_typeof(g.default_session_options -> 'default_kernel_execution_spec' -> 'resource_input' -> 'resources') = 'array'
         THEN g.default_session_options -> 'default_kernel_execution_spec' -> 'resource_input' -> 'resources'
         ELSE '[]'::jsonb END) r;

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT g.name, m.id AS value INTO bad
    FROM public.resource_groups g
    JOIN pg_temp.group_session_profile s ON s.resource_group_id = g.id
    CROSS JOIN LATERAL jsonb_array_elements(
        CASE WHEN jsonb_typeof(g.default_session_options -> 'default_kernel_execution_spec' -> 'mounts') = 'array'
             THEN g.default_session_options -> 'default_kernel_execution_spec' -> 'mounts' ELSE '[]'::jsonb END) e
    CROSS JOIN LATERAL (SELECT regexp_replace(COALESCE(e ->> 'vfolder_id', e ->> 'vfid'), '^.*/', '') AS id) m
    WHERE NOT EXISTS (SELECT 1 FROM public.vfolders v WHERE replace(v.id::text, '-', '') = replace(lower(m.id), '-', ''))
    ORDER BY g.name LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the default kernel of resource group % mounts the folder %, which does not exist', bad.name, bad.value;
    END IF;
END
$$;
-- +goose StatementEnd

INSERT INTO public.session_profile_mounts (session_profile_id, vfolder_id, mount_destination, subpath, mount_permission)
SELECT s.session_profile_id,
       regexp_replace(COALESCE(e ->> 'vfolder_id', e ->> 'vfid'), '^.*/', '')::uuid,
       COALESCE(e ->> 'mount_destination', e ->> 'kernel_path'),
       COALESCE(e ->> 'subpath', e ->> 'vfsubpath'),
       e ->> 'mount_perm'
FROM public.resource_groups g
JOIN pg_temp.group_session_profile s ON s.resource_group_id = g.id
CROSS JOIN LATERAL jsonb_array_elements(
    CASE WHEN jsonb_typeof(g.default_session_options -> 'default_kernel_execution_spec' -> 'mounts') = 'array'
         THEN g.default_session_options -> 'default_kernel_execution_spec' -> 'mounts' ELSE '[]'::jsonb END) e;

-- The names are migrated-<n> for the n that no session profile uses yet.
-- A user that runs sessions with sudo or with extra groups: one profile for each combination of the two.
CREATE TEMPORARY TABLE pg_temp.user_session_profile (
    session_profile_id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name text NOT NULL,
    container_uid integer,
    container_main_gid integer,
    use_sudo boolean NOT NULL,
    supplementary_gids integer[] NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.user_session_profile (name, container_uid, container_main_gid, use_sudo, supplementary_gids)
WITH combos AS (
    SELECT c.*, row_number() OVER (ORDER BY c.container_uid, c.container_main_gid, c.use_sudo, c.gids::text) AS rank
    FROM (
        SELECT DISTINCT u.container_uid, u.container_main_gid, u.sudo_session_enabled AS use_sudo, COALESCE(u.container_gids, '{}') AS gids
        FROM public.users u
        WHERE u.sudo_session_enabled OR cardinality(u.container_gids) > 0 OR u.container_uid IS NOT NULL OR u.container_main_gid IS NOT NULL
    ) c
), free AS (
    SELECT g.n, row_number() OVER (ORDER BY g.n) AS rank
    FROM generate_series(1, (SELECT count(*) FROM public.session_profiles) + (SELECT count(*) FROM combos)) g(n)
    WHERE NOT EXISTS (SELECT 1 FROM public.session_profiles sp WHERE sp.name = 'migrated-' || g.n)
)
SELECT 'migrated-' || free.n, combos.container_uid, combos.container_main_gid, combos.use_sudo, combos.gids
FROM combos JOIN free ON free.rank = combos.rank;

INSERT INTO public.session_profiles (id, name, container_uid, container_main_gid, use_sudo, supplementary_gids)
SELECT session_profile_id, name, container_uid, container_main_gid, use_sudo, supplementary_gids FROM pg_temp.user_session_profile;

UPDATE public.users u
SET session_profile_id = p.session_profile_id
FROM pg_temp.user_session_profile p
WHERE (u.sudo_session_enabled OR cardinality(u.container_gids) > 0 OR u.container_uid IS NOT NULL OR u.container_main_gid IS NOT NULL)
  AND p.container_uid IS NOT DISTINCT FROM u.container_uid AND p.container_main_gid IS NOT DISTINCT FROM u.container_main_gid
  AND p.use_sudo = u.sudo_session_enabled AND p.supplementary_gids = COALESCE(u.container_gids, '{}');

-- One statement rewrites the resource groups, the column that was nullable and the profile ids
-- included. A group that main read as inactive (is_active NULL) is inactive.
UPDATE public.resource_groups g
SET scheduling_profile_id = p.scheduling_profile_id,
    session_profile_id = p.session_profile_id,
    is_active = COALESCE(g.is_active, false),
    allowed_session_types = CASE WHEN jsonb_typeof(g.scheduler_opts -> 'allowed_session_types') = 'array'
        THEN COALESCE((
            SELECT array_agg(lower(t) ORDER BY o) FROM jsonb_array_elements_text(g.scheduler_opts -> 'allowed_session_types') WITH ORDINALITY AS a(t, o)
        ), ARRAY[]::text[])::character varying[]
        ELSE ARRAY['interactive', 'batch', 'inference']::character varying[] END
FROM pg_temp.group_profile p
WHERE p.resource_group_id = g.id;

ALTER TABLE public.resource_groups
    ALTER COLUMN scheduling_profile_id SET NOT NULL,
    ALTER COLUMN allowed_session_types SET NOT NULL,
    ALTER COLUMN allowed_session_types SET DEFAULT ARRAY['interactive', 'batch', 'inference']::character varying[],
    ALTER COLUMN is_active SET NOT NULL,
    ALTER COLUMN is_active SET DEFAULT true,
    ALTER COLUMN use_host_network SET DEFAULT false,
    DROP COLUMN wsproxy_addr,
    DROP COLUMN wsproxy_api_token,
    DROP COLUMN driver,
    DROP COLUMN driver_opts,
    DROP COLUMN scheduler,
    DROP COLUMN scheduler_opts,
    DROP COLUMN fair_share_spec,
    DROP COLUMN default_session_options,
    DROP COLUMN default_deployment_options,
    ADD CONSTRAINT fk_resource_groups_scheduling_profile_id_scheduling_profiles FOREIGN KEY (scheduling_profile_id) REFERENCES public.scheduling_profiles(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_resource_groups_session_profile_id_session_profiles FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE RESTRICT;

ALTER TABLE public.users
    ADD CONSTRAINT fk_users_session_profile_id_session_profiles FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE RESTRICT;
ALTER TABLE public.projects
    ADD CONSTRAINT fk_projects_session_profile_id_session_profiles FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE RESTRICT;
ALTER TABLE public.domains
    ADD CONSTRAINT fk_domains_session_profile_id_session_profiles FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE RESTRICT;

DROP INDEX public.ix_resource_groups_is_active;
DROP INDEX public.ix_resource_groups_is_public;
CREATE INDEX ix_resource_groups_created_at ON public.resource_groups USING btree (created_at);
CREATE INDEX ix_resource_groups_scheduling_profile_id ON public.resource_groups USING btree (scheduling_profile_id);
CREATE INDEX ix_resource_groups_session_profile_id ON public.resource_groups USING btree (session_profile_id);
CREATE INDEX ix_users_session_profile_id ON public.users USING btree (session_profile_id);
CREATE INDEX ix_projects_session_profile_id ON public.projects USING btree (session_profile_id);
CREATE INDEX ix_domains_session_profile_id ON public.domains USING btree (session_profile_id);

DROP FUNCTION pg_temp.json_numeric(text, jsonb);
DROP FUNCTION pg_temp.slot_type_id(text, text);
