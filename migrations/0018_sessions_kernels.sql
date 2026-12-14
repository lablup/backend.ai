-- The session, its kernel groups, its kernels and the resource allocations of the kernels.
-- Every execution setting lives in the kernel group; the session keeps the request, the placement
-- and the lifecycle; the kernel keeps its own lifecycle and the agent it runs on. sessions and
-- kernels are the large tables: each is changed by one UPDATE and one ALTER TABLE for the
-- statements that rewrite it. unfinished_sessions has already stopped the migration when a session is not finished.

-- +goose Up

-- A value the conversion cannot carry stops it, with the row.
-- +goose StatementBegin
DO $$
DECLARE
    bad record;
    skipped bigint;
BEGIN
    SELECT k.id, k.session_id, s.name AS session_name, k.resource_opts ->> 'shmem' AS shmem INTO bad
    FROM public.kernels k
    JOIN public.sessions s ON s.id = k.session_id
    WHERE k.resource_opts ->> 'shmem' IS NOT NULL AND k.resource_opts ->> 'shmem' !~ '^[0-9]+(\.[0-9]+)?$'
    ORDER BY k.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the kernel % of the session % (name %) has the shared memory size %, which is not a number of bytes',
            bad.id, bad.session_id, COALESCE(bad.session_name, '-'), bad.shmem;
    END IF;

    SELECT s.id, s.name, s.batch_timeout INTO bad
    FROM public.sessions s
    WHERE s.batch_timeout < 0 OR s.batch_timeout > 2147483647
    ORDER BY s.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the session % (name %) has the batch timeout %, which does not fit in the seconds of an integer',
            bad.id, COALESCE(bad.name, '-'), bad.batch_timeout;
    END IF;

    SELECT count(*) INTO skipped
    FROM public.kernels k
    CROSS JOIN LATERAL unnest(k.environ) AS e(entry)
    WHERE k.kernel_group_id IS NULL AND (strpos(e.entry, '=') = 0 OR split_part(e.entry, '=', 1) !~ '^[A-Za-z_][A-Za-z0-9_]*$');
    IF skipped > 0 THEN
        RAISE NOTICE '% environment variables of the kernels without a kernel group are not valid names and are left out', skipped;
    END IF;

    SELECT count(*) INTO skipped
    FROM public.kernels k
    CROSS JOIN LATERAL jsonb_array_elements(COALESCE(k.vfolder_mounts, '[]'::jsonb)) AS e(mount)
    WHERE k.kernel_group_id IS NULL
        AND NOT EXISTS (
            SELECT 1 FROM public.vfolders v
            WHERE (e.mount ->> 'vfid') ~* '^([^/]*/)?[0-9a-f]{32}$'
                AND v.id = CASE WHEN (e.mount ->> 'vfid') ~* '^([^/]*/)?[0-9a-f]{32}$' THEN regexp_replace(e.mount ->> 'vfid', '^.*/', '')::uuid END
        );
    IF skipped > 0 THEN
        RAISE NOTICE '% mounts of the kernels without a kernel group name a folder that does not exist and are left out', skipped;
    END IF;

    SELECT count(*) INTO skipped
    FROM (
        SELECT 1
        FROM public.kernels k
        CROSS JOIN LATERAL jsonb_array_elements(COALESCE(k.vfolder_mounts, '[]'::jsonb)) AS e(mount)
        WHERE k.kernel_group_id IS NULL
        GROUP BY k.id, e.mount ->> 'kernel_path'
        HAVING count(*) > 1
    ) d;
    IF skipped > 0 THEN
        RAISE NOTICE '% mount destinations are used by more than one mount of a kernel without a kernel group: the first mount stays', skipped;
    END IF;
END
$$;
-- +goose StatementEnd

------------------------------------------------------------------------------------------------
-- kernel groups
------------------------------------------------------------------------------------------------

ALTER TABLE public.kernel_groups
    ADD COLUMN replica_count integer,
    ADD COLUMN image_name character varying(512),
    ADD COLUMN architecture character varying(32),
    ADD COLUMN bootstrap_script text,
    ADD CONSTRAINT uq_kernel_groups_session_id_id UNIQUE (session_id, id);

-- main did not fill the groups of the kernels it had before the groups existed: one group for each
-- role of a session. The first kernel of the role (smallest cluster_idx) supplies the settings;
-- the environment, the requested resources and the mounts follow it.
WITH rep AS (
    SELECT DISTINCT ON (k.session_id, k.cluster_role)
        k.id AS kernel_id, k.session_id, k.cluster_role, k.image_id, k.startup_command, k.preopen_ports, k.created_at,
        CASE WHEN k.resource_opts ->> 'shmem' IS NOT NULL THEN (k.resource_opts ->> 'shmem')::numeric::bigint END AS shmem,
        k.environ, k.vfolder_mounts
    FROM public.kernels k
    WHERE k.kernel_group_id IS NULL
        AND NOT EXISTS (SELECT 1 FROM public.kernel_groups g WHERE g.session_id = k.session_id AND g.role = k.cluster_role)
    ORDER BY k.session_id, k.cluster_role, k.cluster_idx, k.id
),
new_groups AS (
    INSERT INTO public.kernel_groups (session_id, role, image_id, shmem, startup_command, preopen_ports, created_at)
    SELECT r.session_id, r.cluster_role, r.image_id, r.shmem, r.startup_command, COALESCE(r.preopen_ports, '{}'), r.created_at
    FROM rep r
    RETURNING id, session_id, role
),
environ AS (
    INSERT INTO public.kernel_group_environ (kernel_group_id, key, value)
    SELECT g.id, split_part(u.entry, '=', 1), substr(u.entry, strpos(u.entry, '=') + 1)
    FROM new_groups g
    JOIN rep r ON r.session_id = g.session_id AND r.cluster_role = g.role
    CROSS JOIN LATERAL unnest(r.environ) WITH ORDINALITY AS u(entry, n)
    WHERE strpos(u.entry, '=') > 0 AND split_part(u.entry, '=', 1) ~ '^[A-Za-z_][A-Za-z0-9_]*$'
    ORDER BY g.id, u.n
    ON CONFLICT (kernel_group_id, key) DO NOTHING
    RETURNING 1
),
slots AS (
    INSERT INTO public.kernel_group_resource_slots (kernel_group_id, slot_name, quantity)
    SELECT g.id, ra.slot_name, ra.requested
    FROM new_groups g
    JOIN rep r ON r.session_id = g.session_id AND r.cluster_role = g.role
    JOIN public.resource_allocations ra ON ra.kernel_id = r.kernel_id
    RETURNING 1
),
mounts AS (
    INSERT INTO public.kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, vfsubpath, mount_destination, mount_perm)
    SELECT DISTINCT ON (g.id, m.kernel_path) g.id, v.id, COALESCE(m.vfsubpath, '.'), m.kernel_path, m.mount_perm
    FROM new_groups g
    JOIN rep r ON r.session_id = g.session_id AND r.cluster_role = g.role
    CROSS JOIN LATERAL jsonb_array_elements(COALESCE(r.vfolder_mounts, '[]'::jsonb)) WITH ORDINALITY AS e(mount, n)
    CROSS JOIN LATERAL (
        SELECT e.mount ->> 'vfid' AS vfid, e.mount ->> 'vfsubpath' AS vfsubpath,
               e.mount ->> 'kernel_path' AS kernel_path, e.mount ->> 'mount_perm' AS mount_perm
    ) m
    JOIN public.vfolders v ON v.id = CASE WHEN m.vfid ~* '^([^/]*/)?[0-9a-f]{32}$' THEN regexp_replace(m.vfid, '^.*/', '')::uuid END
    WHERE m.kernel_path IS NOT NULL AND m.mount_perm IS NOT NULL
    ORDER BY g.id, m.kernel_path, e.n
    RETURNING 1
)
SELECT count(*) FROM new_groups;

-- The kernel of a group that is first by cluster_idx supplies the image name, the architecture and
-- the bootstrap script; the number of replicas is the one the session recorded or the number of kernels.
UPDATE public.kernel_groups g
SET image_name = f.image,
    architecture = f.architecture,
    bootstrap_script = f.bootstrap_script,
    replica_count = GREATEST(1, COALESCE((
        SELECT (kg ->> 'replica_count')::integer
        FROM public.sessions s
        CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(s.options -> 'kernel_groups') = 'array' THEN s.options -> 'kernel_groups' ELSE '[]'::jsonb END) AS kg
        WHERE s.id = g.session_id AND kg ->> 'role' = g.role AND kg ->> 'replica_count' ~ '^[0-9]+$'
        LIMIT 1
    ), f.replicas, 1))
FROM (
    SELECT DISTINCT ON (k.session_id, k.cluster_role) k.session_id, k.cluster_role, k.image, k.architecture, k.bootstrap_script,
        count(*) OVER (PARTITION BY k.session_id, k.cluster_role)::integer AS replicas
    FROM public.kernels k
    ORDER BY k.session_id, k.cluster_role, k.cluster_idx, k.id
) f
WHERE f.session_id = g.session_id AND f.cluster_role = g.role;

UPDATE public.kernel_groups SET replica_count = 1 WHERE replica_count IS NULL;

ALTER TABLE public.kernel_groups
    DROP COLUMN requested_starts_at,
    DROP COLUMN batch_timeout_sec,
    ALTER COLUMN replica_count SET NOT NULL,
    ADD CONSTRAINT ck_kernel_groups_replica_count CHECK (replica_count >= 1),
    ADD CONSTRAINT ck_kernel_groups_bootstrap_script_length CHECK (char_length(bootstrap_script) <= 65536);

-- The slot of a group is the resource slot type; deleting the group deletes the slots.
ALTER TABLE public.kernel_group_resource_slots ADD COLUMN resource_slot_type_id uuid;

UPDATE public.kernel_group_resource_slots s
SET resource_slot_type_id = rst.id
FROM public.resource_slot_types rst
WHERE rst.slot_name = s.slot_name;

ALTER TABLE public.kernel_group_resource_slots
    DROP CONSTRAINT uq_kernel_group_resource_slots_kernel_group_id,
    DROP CONSTRAINT fk_kernel_group_resource_slots_kernel_group_id_kernel_groups,
    DROP COLUMN slot_name,
    ALTER COLUMN resource_slot_type_id SET NOT NULL,
    ADD CONSTRAINT uq_kernel_group_resource_slots_kernel_group_id UNIQUE (kernel_group_id, resource_slot_type_id),
    ADD CONSTRAINT fk_kernel_group_resource_slots_kernel_group_id_kernel_groups FOREIGN KEY (kernel_group_id) REFERENCES public.kernel_groups(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_kernel_group_resource_slots_slot_type_id_resource_slot_types FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT;

CREATE INDEX ix_kernel_group_resource_slots_resource_slot_type_id ON public.kernel_group_resource_slots USING btree (resource_slot_type_id);

ALTER TABLE public.kernel_group_vfolder_mounts RENAME COLUMN vfsubpath TO subpath;

------------------------------------------------------------------------------------------------
-- resource allocations
------------------------------------------------------------------------------------------------

-- An allocation of a finished kernel is free: at the end of the kernel, or now when it has none.
UPDATE public.resource_allocations ra
SET free_at = COALESCE(k.terminated_at, now())
FROM public.kernels k
WHERE k.id = ra.kernel_id AND ra.free_at IS NULL AND upper(k.status) IN ('TERMINATED', 'ERROR', 'CANCELLED');

ALTER TABLE public.resource_allocations ADD COLUMN resource_slot_type_id uuid;

UPDATE public.resource_allocations ra
SET resource_slot_type_id = rst.id
FROM public.resource_slot_types rst
WHERE rst.slot_name = ra.slot_name;

ALTER TABLE public.resource_allocations
    DROP CONSTRAINT pk_resource_allocations,
    DROP CONSTRAINT uq_resource_allocations_id,
    DROP COLUMN slot_name,
    ALTER COLUMN resource_slot_type_id SET NOT NULL,
    ALTER COLUMN prereserved SET DEFAULT 0,
    ADD CONSTRAINT pk_resource_allocations PRIMARY KEY (id),
    ADD CONSTRAINT uq_resource_allocations_kernel_id UNIQUE (kernel_id, resource_slot_type_id),
    ADD CONSTRAINT fk_resource_allocations_slot_type_id_resource_slot_types FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_resource_allocations_quantities_non_negative CHECK (requested >= 0 AND prereserved >= 0 AND reserved >= 0 AND (used IS NULL OR used >= 0));

ALTER TABLE public.resource_allocations RENAME COLUMN free_at TO freed_at;

DROP INDEX IF EXISTS public.ix_ra_kernel_slot;
DROP INDEX IF EXISTS public.ix_ra_occupied;
CREATE INDEX ix_resource_allocations_resource_slot_type_id ON public.resource_allocations USING btree (resource_slot_type_id);
CREATE INDEX ix_resource_allocations_occupied ON public.resource_allocations USING btree (kernel_id) WHERE freed_at IS NULL;
CREATE INDEX ix_resource_allocations_created_at ON public.resource_allocations USING btree (created_at);

------------------------------------------------------------------------------------------------
-- sessions
------------------------------------------------------------------------------------------------

-- A persistent network that the table of networks does not know is left out of the session.
-- +goose StatementBegin
DO $$
DECLARE
    skipped bigint;
BEGIN
    SELECT count(*) INTO skipped
    FROM public.sessions s
    WHERE NOT s.use_host_network AND lower(COALESCE(s.network_type, '')) = 'persistent'
        AND NOT EXISTS (
            SELECT 1 FROM public.networks n
            WHERE s.network_id ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
                AND n.id = CASE WHEN s.network_id ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN s.network_id::uuid END
        );
    IF skipped > 0 THEN
        RAISE NOTICE '% sessions have a persistent network that no longer exists: their network is cleared', skipped;
    END IF;
END
$$;
-- +goose StatementEnd

-- The partial unique index of main tests the upper case status names: drop it before the UPDATE
-- changes them, or two finished sessions of one name and one user collide.
DROP INDEX public.ix_sessions_unique_name_per_user_nonterminal;

ALTER TABLE public.sessions
    ADD COLUMN agent_selection_policy character varying(32),
    ADD COLUMN handler_options jsonb,
    ADD COLUMN interpolation jsonb,
    ADD COLUMN use_sudo boolean DEFAULT false NOT NULL,
    ADD COLUMN network_uuid uuid,
    ADD COLUMN desired_state character varying(32),
    ADD COLUMN state_changed_at timestamp with time zone,
    ADD COLUMN force_requested_at timestamp with time zone,
    ADD COLUMN updated_at timestamp with time zone;

-- priority is the tier of the session; the preemption priority job_priority takes the name.
ALTER TABLE public.sessions RENAME COLUMN priority TO tier;
ALTER TABLE public.sessions RENAME COLUMN job_priority TO priority;
ALTER TABLE public.sessions RENAME COLUMN group_id TO project_id;
ALTER TABLE public.sessions RENAME COLUMN user_uuid TO user_id;
ALTER TABLE public.sessions RENAME COLUMN status TO state;
ALTER TABLE public.sessions RENAME COLUMN starts_at TO started_at;
ALTER TABLE public.sessions RENAME COLUMN batch_timeout TO batch_timeout_sec;

UPDATE public.sessions s
SET name = COALESCE(s.name, s.id::text),
    session_type = lower(s.session_type),
    cluster_mode = replace(lower(s.cluster_mode), '_', '-'),
    agent_selection_policy = COALESCE(s.options ->> 'agent_selection_policy', 'preferred'),
    handler_options = CASE
        WHEN jsonb_typeof(s.options -> 'handler_options') = 'object' THEN jsonb_build_object(
            'default', COALESCE(s.options -> 'handler_options' -> 'default', '{}'::jsonb),
            'by_handler', COALESCE((
                SELECT jsonb_object_agg(m.new_name, e.value)
                FROM jsonb_each(CASE WHEN jsonb_typeof(s.options -> 'handler_options' -> 'by_handler') = 'object' THEN s.options -> 'handler_options' -> 'by_handler' ELSE '{}'::jsonb END) e
                JOIN (VALUES ('schedule-sessions', 'schedule'), ('check-precondition', 'prepare'), ('start-sessions', 'create'), ('terminate-sessions', 'terminate')) m(old_name, new_name)
                    ON m.old_name = e.key
            ), '{}'::jsonb))
        ELSE '{}'::jsonb END,
    interpolation = CASE WHEN jsonb_typeof(s.options -> 'interpolation') = 'object' THEN s.options -> 'interpolation' END,
    use_sudo = COALESCE((
        SELECT bool_or((k.internal_data ->> 'sudo_session_enabled')::boolean)
        FROM public.kernels k
        WHERE k.session_id = s.id
    ), false),
    network_type = CASE WHEN s.use_host_network THEN 'host' ELSE lower(s.network_type) END,
    network_uuid = CASE
        WHEN NOT s.use_host_network AND lower(COALESCE(s.network_type, '')) = 'persistent'
            AND s.network_id ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
        THEN (SELECT n.id FROM public.networks n WHERE n.id = s.network_id::uuid) END,
    desired_state = 'terminated',
    state_changed_at = c.changed_at,
    terminated_at = COALESCE(s.terminated_at, c.changed_at),
    updated_at = GREATEST(s.created_at, c.changed_at, COALESCE(s.terminated_at, c.changed_at)),
    result = CASE WHEN upper(s.state) = 'ERROR' THEN 'failure' ELSE lower(s.result) END,
    state = CASE WHEN upper(s.state) = 'CANCELLED' THEN 'cancelled' ELSE 'terminated' END
FROM (
    SELECT x.id,
        COALESCE(
            CASE WHEN x.status_history ->> upper(x.state) ~ '^[0-9]{4}-[0-9]{2}-[0-9]{2}[T ]' THEN (x.status_history ->> upper(x.state))::timestamptz END,
            x.terminated_at, x.created_at) AS changed_at
    FROM public.sessions x
) c
WHERE c.id = s.id;

-- +goose StatementBegin
DO $$
DECLARE
    cleared bigint;
BEGIN
    SELECT count(*) INTO cleared
    FROM (
        SELECT row_number() OVER (PARTITION BY c.replica_id ORDER BY c.created_at DESC, c.id DESC) AS rank
        FROM (
            SELECT s.id, s.created_at,
                COALESCE(s.replica_id, (SELECT r.id FROM public.replicas r WHERE r.session = s.id ORDER BY r.created_at, r.id LIMIT 1)) AS replica_id
            FROM public.sessions s
        ) c
        WHERE c.replica_id IS NOT NULL
    ) ranked
    WHERE ranked.rank > 1;
    IF cleared > 0 THEN
        RAISE NOTICE '% sessions point at a replica that a newer session also points at: their replica is cleared', cleared;
    END IF;
END
$$;
-- +goose StatementEnd

-- A replica that a session served (replicas.session) is recorded on the session when it is not.
-- One replica has one session: the newest session keeps it.
WITH candidates AS (
    SELECT s.id AS session_id,
        COALESCE(s.replica_id, (
            SELECT r.id FROM public.replicas r WHERE r.session = s.id ORDER BY r.created_at, r.id LIMIT 1
        )) AS replica_id,
        s.created_at
    FROM public.sessions s
),
ranked AS (
    SELECT c.session_id, c.replica_id,
        row_number() OVER (PARTITION BY c.replica_id ORDER BY c.created_at DESC, c.session_id DESC) AS rank
    FROM candidates c
    WHERE c.replica_id IS NOT NULL
)
UPDATE public.sessions s
SET replica_id = CASE WHEN r.rank = 1 THEN r.replica_id END
FROM ranked r
WHERE r.session_id = s.id AND s.replica_id IS DISTINCT FROM CASE WHEN r.rank = 1 THEN r.replica_id END;

ALTER TABLE public.sessions
    DROP CONSTRAINT fk_sessions_group_id_groups,
    DROP CONSTRAINT fk_sessions_user_uuid_users,
    DROP CONSTRAINT fk_sessions_resource_group_id_scaling_groups,
    DROP COLUMN creation_id,
    DROP COLUMN options,
    DROP COLUMN agent_ids,
    DROP COLUMN scaling_group_name,
    DROP COLUMN target_sgroup_names,
    DROP COLUMN domain_name,
    DROP COLUMN domain_id,
    DROP COLUMN access_key,
    DROP COLUMN images,
    DROP COLUMN image_ids,
    DROP COLUMN vfolder_mounts,
    DROP COLUMN environ,
    DROP COLUMN bootstrap_script,
    DROP COLUMN use_host_network,
    DROP COLUMN timeout,
    DROP COLUMN status_info,
    DROP COLUMN status_data,
    DROP COLUMN status_history,
    DROP COLUMN startup_command,
    DROP COLUMN num_queries,
    DROP COLUMN last_stat,
    DROP COLUMN network_id,
    ALTER COLUMN name SET NOT NULL,
    ALTER COLUMN state TYPE character varying(32),
    ALTER COLUMN state DROP DEFAULT,
    ALTER COLUMN result SET DEFAULT 'undefined',
    ALTER COLUMN session_type DROP DEFAULT,
    ALTER COLUMN cluster_mode SET DEFAULT 'single-node',
    ALTER COLUMN batch_timeout_sec TYPE integer,
    ALTER COLUMN agent_selection_policy SET NOT NULL,
    ALTER COLUMN handler_options SET NOT NULL,
    ALTER COLUMN desired_state SET NOT NULL,
    ALTER COLUMN state_changed_at SET NOT NULL,
    ALTER COLUMN updated_at SET NOT NULL,
    ALTER COLUMN use_sudo DROP DEFAULT,
    ALTER COLUMN use_sudo SET DEFAULT false,
    ADD CONSTRAINT fk_sessions_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_sessions_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE SET NULL,
    ADD CONSTRAINT fk_sessions_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_sessions_network_uuid_networks FOREIGN KEY (network_uuid) REFERENCES public.networks(id) ON DELETE SET NULL,
    ADD CONSTRAINT ck_sessions_desired_state CHECK (desired_state IN ('running', 'stopped', 'terminated')),
    ADD CONSTRAINT ck_sessions_state CHECK (state IN ('pending', 'reserved', 'preparing', 'creating', 'running', 'stopping', 'stopped', 'terminating', 'terminated', 'cancelled')),
    ADD CONSTRAINT ck_sessions_terminated_at CHECK ((state IN ('terminated', 'cancelled')) = (terminated_at IS NOT NULL)),
    ADD CONSTRAINT ck_sessions_network_type CHECK (network_uuid IS NULL OR network_type = 'persistent'),
    ADD CONSTRAINT ck_sessions_force_requested CHECK (force_requested_at IS NULL OR desired_state = 'terminated'),
    ADD CONSTRAINT ck_sessions_handler_options_object CHECK (jsonb_typeof(handler_options) = 'object'),
    ADD CONSTRAINT ck_sessions_handler_options_size CHECK (octet_length(handler_options::text) <= 8192),
    ADD CONSTRAINT ck_sessions_interpolation_object CHECK (interpolation IS NULL OR jsonb_typeof(interpolation) = 'object'),
    ADD CONSTRAINT ck_sessions_interpolation_size CHECK (interpolation IS NULL OR octet_length(interpolation::text) <= 8192);

ALTER TABLE public.sessions RENAME COLUMN network_uuid TO network_id;
ALTER TABLE public.sessions RENAME CONSTRAINT fk_sessions_network_uuid_networks TO fk_sessions_network_id_networks;

DROP INDEX IF EXISTS public.ix_session_status_with_priority;
DROP INDEX IF EXISTS public.ix_sessions_created_at;
DROP INDEX IF EXISTS public.ix_sessions_priority;
DROP INDEX IF EXISTS public.ix_sessions_result;
DROP INDEX IF EXISTS public.ix_sessions_session_type;
DROP INDEX IF EXISTS public.ix_sessions_status;
DROP INDEX IF EXISTS public.ix_sessions_terminated_at;
DROP INDEX IF EXISTS public.ix_sessions_updated_order;

CREATE UNIQUE INDEX uq_sessions_user_name_unfinished ON public.sessions USING btree (user_id, name) WHERE state NOT IN ('terminated', 'cancelled');
CREATE UNIQUE INDEX uq_sessions_replica_id ON public.sessions USING btree (replica_id) WHERE replica_id IS NOT NULL;
CREATE INDEX ix_sessions_unfinished ON public.sessions USING btree (state, state_changed_at) WHERE state NOT IN ('stopped', 'terminated', 'cancelled');
CREATE INDEX ix_sessions_stopping ON public.sessions USING btree (desired_state, state) WHERE desired_state IN ('stopped', 'terminated') AND state NOT IN ('stopped', 'terminated', 'cancelled');
CREATE INDEX ix_sessions_pending ON public.sessions USING btree (resource_group_id, tier DESC, created_at) WHERE state = 'pending';
CREATE INDEX ix_sessions_force_requested ON public.sessions USING btree (id) WHERE force_requested_at IS NOT NULL AND terminated_at IS NULL;
CREATE INDEX ix_sessions_project_id ON public.sessions USING btree (project_id, created_at, id);
CREATE INDEX ix_sessions_user_id ON public.sessions USING btree (user_id, created_at, id);
CREATE INDEX ix_sessions_network_id ON public.sessions USING btree (network_id);
CREATE INDEX ix_sessions_created_at ON public.sessions USING btree (created_at, id);
CREATE INDEX ix_sessions_updated_at ON public.sessions USING btree (updated_at, id);
CREATE INDEX ix_sessions_started_at ON public.sessions USING btree (started_at, id);
CREATE INDEX ix_sessions_terminated_at ON public.sessions USING btree (terminated_at, id);

------------------------------------------------------------------------------------------------
-- kernels
------------------------------------------------------------------------------------------------

ALTER TABLE public.kernels
    ADD COLUMN agent_id uuid,
    ADD COLUMN is_current boolean DEFAULT true NOT NULL,
    ADD COLUMN state_changed_at timestamp with time zone,
    ADD COLUMN exit_code integer,
    ADD COLUMN updated_at timestamp with time zone;

ALTER TABLE public.kernels RENAME COLUMN gids TO supplementary_gids;
ALTER TABLE public.kernels RENAME COLUMN status TO state;
ALTER TABLE public.kernels RENAME COLUMN starts_at TO started_at;

-- A kernel row is rewritten once; the restarts of main wrote the same row again, so every kernel is current.
UPDATE public.kernels k
SET agent_id = (SELECT a.id FROM public.agents a WHERE a.name = k.agent),
    kernel_group_id = COALESCE(k.kernel_group_id, (
        SELECT g.id FROM public.kernel_groups g WHERE g.session_id = k.session_id AND g.role = k.cluster_role
    )),
    state_changed_at = c.changed_at,
    terminated_at = COALESCE(k.terminated_at, c.changed_at),
    updated_at = GREATEST(k.created_at, c.changed_at, COALESCE(k.terminated_at, c.changed_at)),
    exit_code = CASE WHEN jsonb_typeof(k.status_data -> 'kernel' -> 'exit_code') = 'number' THEN (k.status_data -> 'kernel' ->> 'exit_code')::numeric::integer END,
    result = CASE WHEN upper(k.state) = 'ERROR' THEN 'failure' ELSE lower(k.result) END,
    state = CASE WHEN upper(k.state) = 'CANCELLED' THEN 'cancelled' ELSE 'terminated' END
FROM (
    SELECT x.id, COALESCE(x.status_changed, x.terminated_at, x.created_at) AS changed_at
    FROM public.kernels x
) c
WHERE c.id = k.id;

ALTER TABLE public.kernels
    DROP CONSTRAINT fk_kernels_agent_agents,
    DROP CONSTRAINT fk_kernels_kernel_group_id_kernel_groups,
    DROP CONSTRAINT fk_kernels_session_id_sessions,
    DROP COLUMN agent,
    DROP COLUMN session_creation_id,
    DROP COLUMN session_name,
    DROP COLUMN session_type,
    DROP COLUMN cluster_mode,
    DROP COLUMN cluster_size,
    DROP COLUMN scaling_group,
    DROP COLUMN resource_group_id,
    DROP COLUMN domain_name,
    DROP COLUMN group_id,
    DROP COLUMN user_uuid,
    DROP COLUMN access_key,
    DROP COLUMN tag,
    DROP COLUMN callback_url,
    DROP COLUMN use_host_network,
    DROP COLUMN cluster_role,
    DROP COLUMN image,
    DROP COLUMN image_id,
    DROP COLUMN architecture,
    DROP COLUMN registry,
    DROP COLUMN environ,
    DROP COLUMN vfolder_mounts,
    DROP COLUMN resource_opts,
    DROP COLUMN bootstrap_script,
    DROP COLUMN startup_command,
    DROP COLUMN preopen_ports,
    DROP COLUMN mounts,
    DROP COLUMN mount_map,
    DROP COLUMN occupied_shares,
    DROP COLUMN stdin_port,
    DROP COLUMN stdout_port,
    DROP COLUMN agent_addr,
    DROP COLUMN container_id,
    DROP COLUMN kernel_host,
    DROP COLUMN repl_in_port,
    DROP COLUMN repl_out_port,
    DROP COLUMN service_ports,
    DROP COLUMN attached_devices,
    DROP COLUMN internal_data,
    DROP COLUMN status_changed,
    DROP COLUMN status_info,
    DROP COLUMN status_data,
    DROP COLUMN status_history,
    DROP COLUMN num_queries,
    DROP COLUMN last_stat,
    DROP COLUMN last_seen,
    ALTER COLUMN kernel_group_id SET NOT NULL,
    ALTER COLUMN state TYPE character varying(32),
    ALTER COLUMN state DROP DEFAULT,
    ALTER COLUMN result SET DEFAULT 'undefined',
    ALTER COLUMN state_changed_at SET NOT NULL,
    ALTER COLUMN updated_at SET NOT NULL,
    ADD CONSTRAINT fk_kernels_session_id_sessions FOREIGN KEY (session_id) REFERENCES public.sessions(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_kernels_kernel_group_id_kernel_groups FOREIGN KEY (session_id, kernel_group_id) REFERENCES public.kernel_groups(session_id, id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_kernels_agent_id_agents FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_kernels_state CHECK (state IN ('pending', 'preparing', 'prepared', 'creating', 'running', 'terminating', 'terminated', 'cancelled')),
    ADD CONSTRAINT ck_kernels_terminated_at CHECK ((state IN ('terminated', 'cancelled')) = (terminated_at IS NOT NULL));

DROP INDEX IF EXISTS public.ix_kernels_created_at;
DROP INDEX IF EXISTS public.ix_kernels_fair_share_running;
DROP INDEX IF EXISTS public.ix_kernels_fair_share_terminated;
DROP INDEX IF EXISTS public.ix_kernels_kernel_group_id;
DROP INDEX IF EXISTS public.ix_kernels_result;
DROP INDEX IF EXISTS public.ix_kernels_session_id;
DROP INDEX IF EXISTS public.ix_kernels_status;
DROP INDEX IF EXISTS public.ix_kernels_status_changed;
DROP INDEX IF EXISTS public.ix_kernels_terminated_at;
DROP INDEX IF EXISTS public.ix_kernels_updated_order;

CREATE INDEX ix_kernels_session_id ON public.kernels USING btree (session_id, created_at, id);
CREATE INDEX ix_kernels_kernel_group_id ON public.kernels USING btree (kernel_group_id);
CREATE INDEX ix_kernels_agent_id ON public.kernels USING btree (agent_id);
CREATE INDEX ix_kernels_created_at ON public.kernels USING btree (created_at, id);
CREATE INDEX ix_kernels_terminated_at ON public.kernels USING btree (terminated_at);
CREATE INDEX ix_kernels_unfinished ON public.kernels USING btree (state, state_changed_at) WHERE state NOT IN ('terminated', 'cancelled');
CREATE UNIQUE INDEX uq_kernels_current_cluster_idx ON public.kernels USING btree (kernel_group_id, cluster_idx) WHERE is_current;
CREATE INDEX ix_kernels_fair_share_running ON public.kernels USING btree (last_observed_at) WHERE started_at IS NOT NULL AND terminated_at IS NULL;
CREATE INDEX ix_kernels_fair_share_terminated ON public.kernels USING btree (terminated_at) WHERE started_at IS NOT NULL AND terminated_at IS NOT NULL;

------------------------------------------------------------------------------------------------
-- the relations of the session
------------------------------------------------------------------------------------------------

ALTER TABLE public.session_dependencies
    DROP CONSTRAINT uq_session_dependencies_id,
    DROP COLUMN id,
    ADD CONSTRAINT ck_session_dependencies_not_self CHECK (session_id <> depends_on);

ALTER TABLE public.session_dependencies RENAME CONSTRAINT sess_dep_pk TO pk_session_dependencies;
DROP INDEX public.ix_session_dependencies_session_id;

ALTER TABLE public.session_designated_agents RENAME TO session_agent_relations;
ALTER TABLE public.session_agent_relations RENAME COLUMN agent_uuid TO agent_id;
ALTER TABLE public.session_agent_relations
    DROP CONSTRAINT pk_session_designated_agents,
    DROP CONSTRAINT uq_session_designated_agents_session_id,
    DROP COLUMN id,
    ADD CONSTRAINT pk_session_agent_relations PRIMARY KEY (session_id, agent_id);
ALTER TABLE public.session_agent_relations RENAME CONSTRAINT fk_session_designated_agents_agent_uuid_agents TO fk_session_agent_relations_agent_id_agents;
ALTER TABLE public.session_agent_relations RENAME CONSTRAINT fk_session_designated_agents_session_id_sessions TO fk_session_agent_relations_session_id_sessions;
ALTER INDEX public.ix_session_designated_agents_agent_uuid RENAME TO ix_session_agent_relations_agent_id;
