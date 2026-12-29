-- The deployment, its revisions, replica groups and replicas, access tokens, auto scaling rules and
-- designated agents take the v2 schema: references by id, a state and a desired state, the
-- strategy as a property of the deployment, and the jsonb lists as tables.
--
-- The three history tables (deployment_history, replica_group_history, route_history) stay: the
-- worker copies their recent rows into transition_history and a later release drops them.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION pg_temp.fail_on_rows(reason text, id_query text) RETURNS void
    LANGUAGE plpgsql
    AS $$
DECLARE
    total bigint;
    listed text;
BEGIN
    EXECUTE pg_catalog.format($f$
        SELECT pg_catalog.count(*),
               pg_catalog.string_agg(x.i::text || COALESCE(' (' || x.n || ')', ''), ', ' ORDER BY x.rn) FILTER (WHERE x.rn <= 20)
        FROM (SELECT t.i, t.n, pg_catalog.row_number() OVER (ORDER BY t.i::text) AS rn FROM (%s) AS t(i, n)) AS x
    $f$, id_query) INTO total, listed;
    IF total > 0 THEN
        RAISE EXCEPTION '%: % rows (at most 20 listed): %', reason, total, listed;
    END IF;
END
$$;
-- +goose StatementEnd

-- ---------------------------------------------------------------------------------------------
-- Rows the migration cannot convert stop it, with the ids of the rows.
-- ---------------------------------------------------------------------------------------------

SELECT pg_temp.fail_on_rows('deployments with a lifecycle_stage that has no state', $q$
    SELECT id, name FROM public.deployments
    WHERE lifecycle_stage NOT IN ('pending', 'created', 'scaling', 'ready', 'deploying', 'destroying', 'destroyed')
$q$);

-- A destroyed deployment of a user that does not exist is deleted below.
SELECT pg_temp.fail_on_rows('deployments that are not destroyed and whose session_owner is not a user', $q$
    SELECT d.id, d.name FROM public.deployments d
    WHERE d.lifecycle_stage <> 'destroyed' AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = d.session_owner)
$q$);

-- A destroyed deployment can have -1 replicas in main: it becomes 0 below.
SELECT pg_temp.fail_on_rows('deployments that are not destroyed and have a negative replicas or desired_replicas', $q$
    SELECT id, name FROM public.deployments WHERE lifecycle_stage <> 'destroyed' AND (replicas < 0 OR desired_replicas < 0)
$q$);

SELECT pg_temp.fail_on_rows('deployments whose options do not hold an agent_selection_policy of strict or preferred, or a timeout over 0', $q$
    SELECT id, name FROM public.deployments
    WHERE pg_catalog.jsonb_typeof(options) <> 'object'
       OR pg_catalog.lower(COALESCE(options ->> 'agent_selection_policy', 'preferred')) NOT IN ('strict', 'preferred')
       OR (pg_catalog.jsonb_typeof(options #> '{handler_options,default,timeout}') = 'number' AND (options #>> '{handler_options,default,timeout}')::numeric < 1)
$q$);

SELECT pg_temp.fail_on_rows('deployment policies whose strategy_spec is not an object of at most 8192 bytes', $q$
    SELECT p.endpoint, d.name FROM public.deployment_policies p JOIN public.deployments d ON d.id = p.endpoint
    WHERE (pg_catalog.jsonb_typeof(p.strategy_spec) = 'object' AND pg_catalog.octet_length(p.strategy_spec::text) <= 8192) IS NOT TRUE
$q$);

SELECT pg_temp.fail_on_rows('replica groups with a lifecycle that has no state', $q$
    SELECT g.id, d.name FROM public.replica_groups g JOIN public.deployments d ON d.id = g.deployment_id
    WHERE g.lifecycle NOT IN ('rolling', 'stable', 'failed', 'draining', 'drained')
$q$);

SELECT pg_temp.fail_on_rows('replica groups with a traffic_weight outside 0 to 100 or a negative desired replica count', $q$
    SELECT g.id, d.name FROM public.replica_groups g JOIN public.deployments d ON d.id = g.deployment_id
    WHERE g.traffic_weight NOT BETWEEN 0 AND 100 OR g.desired_current_replica_count < 0 OR g.desired_target_replica_count < 0
$q$);

SELECT pg_temp.fail_on_rows('replica groups that share a session group', $q$
    SELECT g.id, d.name FROM public.replica_groups g JOIN public.deployments d ON d.id = g.deployment_id
    WHERE EXISTS (SELECT 1 FROM public.replica_groups o WHERE o.session_group_id = g.session_group_id AND o.id <> g.id)
$q$);

SELECT pg_temp.fail_on_rows('replica groups that are the primary or target group of two deployments', $q$
    SELECT primary_replica_group_id, pg_catalog.string_agg(name, ', ') FROM public.deployments WHERE primary_replica_group_id IS NOT NULL GROUP BY primary_replica_group_id HAVING pg_catalog.count(*) > 1
    UNION
    SELECT target_replica_group_id, pg_catalog.string_agg(name, ', ') FROM public.deployments WHERE target_replica_group_id IS NOT NULL GROUP BY target_replica_group_id HAVING pg_catalog.count(*) > 1
$q$);

SELECT pg_temp.fail_on_rows('deployment revisions whose cluster_mode is not single-node or multi-node', $q$
    SELECT r.id, d.name FROM public.deployment_revisions r JOIN public.deployments d ON d.id = r.endpoint
    WHERE pg_catalog.replace(pg_catalog.lower(r.cluster_mode), '_', '-') NOT IN ('single-node', 'multi-node')
$q$);

SELECT pg_temp.fail_on_rows('deployment revisions with a revision_number or cluster_size under 1, a negative termination_grace_period or a model_mount_perm other than ro, rw and wd', $q$
    SELECT r.id, d.name FROM public.deployment_revisions r JOIN public.deployments d ON d.id = r.endpoint
    WHERE r.revision_number < 1 OR r.cluster_size < 1 OR r.termination_grace_period < 0 OR r.model_mount_perm NOT IN ('ro', 'rw', 'wd')
$q$);

SELECT pg_temp.fail_on_rows('deployment revisions whose extra_mounts are not a list of mounts with a mount_perm of ro, rw or wd', $q$
    SELECT r.id, d.name FROM public.deployment_revisions r JOIN public.deployments d ON d.id = r.endpoint
    WHERE pg_catalog.jsonb_typeof(r.extra_mounts) IS DISTINCT FROM 'array'
       OR EXISTS (SELECT 1 FROM pg_catalog.jsonb_array_elements(r.extra_mounts) e
                  WHERE pg_catalog.jsonb_typeof(e) <> 'object'
                     OR (e ->> 'mount_perm' IS NOT NULL AND e ->> 'mount_perm' NOT IN ('ro', 'rw', 'wd')))
$q$);

SELECT pg_temp.fail_on_rows('deployment revisions whose preset_values are not a list', $q$
    SELECT r.id, d.name FROM public.deployment_revisions r JOIN public.deployments d ON d.id = r.endpoint WHERE pg_catalog.jsonb_typeof(r.preset_values) IS DISTINCT FROM 'array'
$q$);

SELECT pg_temp.fail_on_rows('replicas with a status that has no state or a traffic_status other than active and inactive', $q$
    SELECT r.id, d.name FROM public.replicas r JOIN public.deployments d ON d.id = r.endpoint
    WHERE r.status NOT IN ('provisioning', 'running', 'terminating', 'terminated', 'failed_to_start')
       OR r.traffic_status NOT IN ('active', 'inactive')
$q$);

-- An unfinished replica without a replica group takes the primary group of its deployment.
SELECT pg_temp.fail_on_rows('unfinished replicas without a replica group whose deployment has no primary replica group', $q$
    SELECT r.id, d.name FROM public.replicas r JOIN public.deployments d ON d.id = r.endpoint
    WHERE r.replica_group_id IS NULL AND r.status NOT IN ('terminated', 'failed_to_start')
      AND NOT EXISTS (SELECT 1 FROM public.replica_groups g WHERE g.id = d.primary_replica_group_id)
$q$);

-- The retained auto scaling rules: the KERNEL rules of the three utilization metrics and the
-- PROMETHEUS rules that name a preset.
SELECT pg_temp.fail_on_rows('auto scaling rules whose min_threshold or max_threshold is not a number', $q$
    SELECT id, metric_name FROM public.endpoint_auto_scaling_rules
    WHERE ((pg_catalog.lower(metric_source) = 'kernel' AND metric_name IN ('cpu_util', 'mem', 'cuda_util'))
        OR (pg_catalog.lower(metric_source) = 'prometheus' AND prometheus_query_preset_id IS NOT NULL))
      AND (min_threshold !~ '^\s*[-+]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][-+]?[0-9]+)?\s*$'
        OR max_threshold !~ '^\s*[-+]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][-+]?[0-9]+)?\s*$')
$q$);

-- A cooldown_seconds of 0 or less becomes 1 below, the value nearest to no wait. A step_size of 0
-- or less has no value to become.
SELECT pg_temp.fail_on_rows('auto scaling rules without a threshold or with a step_size under 1', $q$
    SELECT id, metric_name FROM public.endpoint_auto_scaling_rules
    WHERE ((pg_catalog.lower(metric_source) = 'kernel' AND metric_name IN ('cpu_util', 'mem', 'cuda_util'))
        OR (pg_catalog.lower(metric_source) = 'prometheus' AND prometheus_query_preset_id IS NOT NULL))
      AND ((min_threshold IS NULL AND max_threshold IS NULL) OR step_size < 1)
$q$);

-- ---------------------------------------------------------------------------------------------
-- Deployments that cannot be kept, and the logs of what is not moved.
-- ---------------------------------------------------------------------------------------------

-- The nodes of the deployments that go, and what goes with them: the roles scoped to them, the shares
-- naming them and the labels (what the graph Teardown removes).
CREATE TEMPORARY TABLE pg_temp.gone_keys (entity_type text NOT NULL, entity_id uuid NOT NULL);

WITH RECURSIVE keys (entity_type, entity_id) AS (
    SELECT 'deployment', d.id FROM public.deployments d
    WHERE d.lifecycle_stage = 'destroyed' AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = d.session_owner)
    UNION
    SELECT x.entity_type, x.entity_id
    FROM keys k
    CROSS JOIN LATERAL (
        SELECT 'role'::text AS entity_type, r.id AS entity_id FROM public.roles r
        WHERE r.scope_type = k.entity_type AND r.scope_id = k.entity_id
        UNION ALL
        SELECT 'entity_share', s.id FROM public.entity_shares s
        WHERE (s.target_entity_type = k.entity_type AND s.target_entity_id = k.entity_id)
           OR (s.recipient_entity_type = k.entity_type AND s.recipient_entity_id = k.entity_id)
    ) x
)
INSERT INTO pg_temp.gone_keys SELECT DISTINCT entity_type, entity_id FROM keys;

DELETE FROM public.entity_labels l USING pg_temp.gone_keys g WHERE l.entity_type = g.entity_type AND l.entity_id = g.entity_id;
DELETE FROM public.entity_fields f USING pg_temp.gone_keys g WHERE f.entity_type = g.entity_type AND f.entity_id = g.entity_id::text;
DELETE FROM public.virtual_entities n USING pg_temp.gone_keys g WHERE n.entity_type = g.entity_type AND n.entity_id = g.entity_id;

DROP TABLE pg_temp.gone_keys;

-- The children of a deleted deployment go with it (foreign keys with CASCADE).
-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
    differing bigint;
    uncreated bigint;
    row_ record;
BEGIN
    -- The delete cascades to the access tokens: count them first.
    SELECT pg_catalog.count(*) INTO removed FROM public.endpoint_tokens t JOIN public.deployments d ON d.id = t.endpoint
    WHERE d.lifecycle_stage = 'destroyed' AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = d.session_owner);
    RAISE NOTICE 'left out % access tokens of the destroyed deployments whose session_owner is not a user', removed;

    DELETE FROM public.deployments d
    WHERE d.lifecycle_stage = 'destroyed' AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = d.session_owner);
    GET DIAGNOSTICS removed = ROW_COUNT;
    RAISE NOTICE 'deleted % destroyed deployments whose session_owner is not a user', removed;

    -- The creator of these is cleared below.
    SELECT pg_catalog.count(*) INTO uncreated FROM public.deployments d
    WHERE d.created_user IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = d.created_user);
    RAISE NOTICE '% deployments have a creator who is not a user, and keep no creator', uncreated;

    -- Only the timeout of the default handler moves. A deployment whose other handler options differ
    -- from the defaults of main (no retry limit on the default, 5 retries on each deploying handler) is counted.
    SELECT pg_catalog.count(*) INTO differing FROM public.deployments
    WHERE (options #>> '{handler_options,default,max_retry_count}') IS NOT NULL
       OR ((options #> '{handler_options,by_handler}') IS NOT NULL AND (options #> '{handler_options,by_handler}') <> '{"deploying-initializing": {"timeout": null, "max_retry_count": 5}, "deploying-provisioning": {"timeout": null, "max_retry_count": 5}, "deploying-promoting": {"timeout": null, "max_retry_count": 5}, "deploying-finalizing": {"timeout": null, "max_retry_count": 5}, "deploying-rolling-back": {"timeout": null, "max_retry_count": 5}}'::jsonb);
    RAISE NOTICE '% deployments have handler options that differ from the defaults; only the timeout of the default moves', differing;

    FOR row_ IN
        SELECT r.endpoint, r.metric_source, r.metric_name FROM public.endpoint_auto_scaling_rules r
        WHERE NOT ((pg_catalog.lower(r.metric_source) = 'kernel' AND r.metric_name IN ('cpu_util', 'mem', 'cuda_util'))
                OR (pg_catalog.lower(r.metric_source) = 'prometheus' AND r.prometheus_query_preset_id IS NOT NULL))
    LOOP
        RAISE NOTICE 'auto scaling rule of deployment % (% %) is not moved', row_.endpoint, row_.metric_source, row_.metric_name;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- A destroyed deployment can have -1 replicas in main. main does not clean up the revisions of a
-- deployment with a limit of 0 or less: the limit means no limit, which is the largest value now.
-- A cooldown_seconds of 0 or less becomes the value nearest to no wait.
-- +goose StatementBegin
DO $$
DECLARE
    negative bigint;
    unlimited bigint;
    cooldowns bigint;
BEGIN
    UPDATE public.deployments SET replicas = GREATEST(replicas, 0), desired_replicas = GREATEST(desired_replicas, 0)
    WHERE replicas < 0 OR desired_replicas < 0;
    GET DIAGNOSTICS negative = ROW_COUNT;
    UPDATE public.deployments SET revision_history_limit = 2147483647 WHERE revision_history_limit <= 0;
    GET DIAGNOSTICS unlimited = ROW_COUNT;
    UPDATE public.endpoint_auto_scaling_rules SET cooldown_seconds = 1
    WHERE cooldown_seconds < 1 AND ((pg_catalog.lower(metric_source) = 'kernel' AND metric_name IN ('cpu_util', 'mem', 'cuda_util'))
        OR (pg_catalog.lower(metric_source) = 'prometheus' AND prometheus_query_preset_id IS NOT NULL));
    GET DIAGNOSTICS cooldowns = ROW_COUNT;
    RAISE NOTICE '% deployments had a negative replica count (now 0), % a revision_history_limit of 0 or less (now 2147483647), % auto scaling rules a cooldown_seconds of 0 or less (now 1)', negative, unlimited, cooldowns;
END
$$;
-- +goose StatementEnd

DELETE FROM public.endpoint_auto_scaling_rules r
WHERE NOT ((pg_catalog.lower(r.metric_source) = 'kernel' AND r.metric_name IN ('cpu_util', 'mem', 'cuda_util'))
        OR (pg_catalog.lower(r.metric_source) = 'prometheus' AND r.prometheus_query_preset_id IS NOT NULL));

-- ---------------------------------------------------------------------------------------------
-- Replica groups
-- ---------------------------------------------------------------------------------------------

ALTER TABLE public.replica_groups ADD COLUMN state character varying(16);
ALTER TABLE public.replica_groups ADD COLUMN state_changed_at timestamp with time zone;
ALTER TABLE public.replica_groups ADD COLUMN traffic_weight_changed_at timestamp with time zone;

-- The references to a revision that does not exist are cleared.
UPDATE public.replica_groups g SET
    state = CASE g.lifecycle
        WHEN 'rolling' THEN 'deploying'
        WHEN 'stable' THEN 'ready'
        WHEN 'draining' THEN 'terminating'
        WHEN 'drained' THEN 'terminated'
        WHEN 'failed' THEN 'terminating'
    END,
    state_changed_at = g.updated_at,
    current_revision_id = (SELECT r.id FROM public.deployment_revisions r WHERE r.id = g.current_revision_id),
    target_revision_id = (SELECT r.id FROM public.deployment_revisions r WHERE r.id = g.target_revision_id);

ALTER TABLE public.replica_groups ALTER COLUMN state SET NOT NULL;
ALTER TABLE public.replica_groups ALTER COLUMN state_changed_at SET NOT NULL;
ALTER TABLE public.replica_groups DROP COLUMN lifecycle;
ALTER TABLE public.replica_groups DROP COLUMN scaling_status;
ALTER TABLE public.replica_groups DROP COLUMN rollout;

ALTER TABLE public.replica_groups RENAME CONSTRAINT fk_replica_groups_deployment_id_endpoints TO fk_replica_groups_deployment_id_deployments;
ALTER TABLE public.replica_groups DROP CONSTRAINT fk_replica_groups_session_group_id_session_groups;
ALTER TABLE public.replica_groups ADD CONSTRAINT fk_replica_groups_session_group_id_session_groups
    FOREIGN KEY (session_group_id) REFERENCES public.session_groups(id) ON DELETE RESTRICT;
ALTER TABLE public.replica_groups ADD CONSTRAINT uq_replica_groups_session_group_id UNIQUE (session_group_id);
ALTER TABLE public.replica_groups ADD CONSTRAINT ck_replica_groups_state CHECK (state IN ('deploying', 'ready', 'terminating', 'terminated'));
ALTER TABLE public.replica_groups ADD CONSTRAINT ck_replica_groups_desired_replica_counts CHECK (desired_current_replica_count >= 0 AND desired_target_replica_count >= 0);
ALTER TABLE public.replica_groups ADD CONSTRAINT ck_replica_groups_traffic_weight CHECK (traffic_weight BETWEEN 0 AND 100);

CREATE INDEX ix_replica_groups_current_revision_id ON public.replica_groups USING btree (current_revision_id);
CREATE INDEX ix_replica_groups_target_revision_id ON public.replica_groups USING btree (target_revision_id);
CREATE INDEX ix_replica_groups_created_at ON public.replica_groups USING btree (created_at, id);
CREATE INDEX ix_replica_groups_updated_at ON public.replica_groups USING btree (updated_at, id);
CREATE INDEX ix_replica_groups_not_terminated ON public.replica_groups USING btree (id) WHERE state <> 'terminated';

-- ---------------------------------------------------------------------------------------------
-- Deployment revisions
-- ---------------------------------------------------------------------------------------------

ALTER TABLE public.deployment_revisions RENAME COLUMN endpoint TO deployment_id;
ALTER TABLE public.deployment_revisions RENAME COLUMN image TO image_id;
ALTER TABLE public.deployment_revisions RENAME COLUMN model TO model_vfolder_id;
ALTER TABLE public.deployment_revisions RENAME COLUMN vfolder_subpath TO model_mount_subpath;
ALTER TABLE public.deployment_revisions RENAME COLUMN model_mount_perm TO model_mount_permission;
ALTER TABLE public.deployment_revisions RENAME CONSTRAINT fk_deployment_revisions_endpoint_endpoints TO fk_deployment_revisions_deployment_id_deployments;
ALTER TABLE public.deployment_revisions RENAME CONSTRAINT fk_deployment_revisions_image_images TO fk_deployment_revisions_image_id_images;
ALTER TABLE public.deployment_revisions RENAME CONSTRAINT fk_deployment_revisions_model_vfolders TO fk_deployment_revisions_model_vfolder_id_vfolders;
ALTER TABLE public.deployment_revisions RENAME CONSTRAINT uq_deployment_revisions_endpoint_revision_number TO uq_deployment_revisions_deployment_id_revision_number;
DROP INDEX public.ix_deployment_revisions_endpoint;

ALTER TABLE public.deployment_revisions ADD COLUMN resource_group_id uuid;
ALTER TABLE public.deployment_revisions ADD COLUMN model_definition_override jsonb;

-- The resource group is found by its name; a revision of a resource group that does not exist keeps NULL.
UPDATE public.deployment_revisions r SET
    resource_group_id = (SELECT g.id FROM public.resource_groups g WHERE g.name = r.resource_group),
    cluster_mode = pg_catalog.replace(pg_catalog.lower(r.cluster_mode), '_', '-');

ALTER TABLE public.deployment_revisions ALTER COLUMN model_mount_permission TYPE character varying(8);
ALTER TABLE public.deployment_revisions ALTER COLUMN cluster_mode SET DEFAULT 'single-node';
ALTER TABLE public.deployment_revisions ADD CONSTRAINT fk_deployment_revisions_resource_group_id_resource_groups
    FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE SET NULL;

CREATE TABLE public.deployment_revision_mounts (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    deployment_revision_id uuid NOT NULL,
    vfolder_id uuid,
    mount_destination character varying(1024),
    mount_permission character varying(8) NOT NULL,
    subpath character varying(1024),
    CONSTRAINT pk_deployment_revision_mounts PRIMARY KEY (id),
    CONSTRAINT fk_deployment_revision_mounts_deployment_revision_id FOREIGN KEY (deployment_revision_id)
        REFERENCES public.deployment_revisions(id) ON DELETE CASCADE,
    CONSTRAINT fk_deployment_revision_mounts_vfolder_id_vfolders FOREIGN KEY (vfolder_id)
        REFERENCES public.vfolders(id) ON DELETE SET NULL,
    CONSTRAINT ck_deployment_revision_mounts_mount_permission CHECK (mount_permission IN ('ro', 'rw', 'wd'))
);

CREATE INDEX ix_deployment_revision_mounts_deployment_revision_id ON public.deployment_revision_mounts USING btree (deployment_revision_id);
CREATE INDEX ix_deployment_revision_mounts_vfolder_id ON public.deployment_revision_mounts USING btree (vfolder_id);

-- The mounts of extra_mounts, in their order. A vfolder that does not exist leaves vfolder_id
-- NULL, so that the activation can tell a mount is missing. A mount without a permission takes
-- the default_mount_permission of its vfolder, and ro when the vfolder is missing or has none.
-- +goose StatementBegin
DO $$
DECLARE
    moved bigint;
    without_permission bigint;
    without_vfolder bigint;
BEGIN
    INSERT INTO public.deployment_revision_mounts (deployment_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
    SELECT r.id,
           (SELECT v.id FROM public.vfolders v
            WHERE v.id = (pg_catalog.regexp_match(COALESCE(m.entry ->> 'vfolder_id', m.entry ->> 'vfid'),
                    '([0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12})$'))[1]::uuid),
           COALESCE(m.entry ->> 'mount_destination', m.entry ->> 'kernel_path'),
           COALESCE(m.entry ->> 'mount_perm',
                    (SELECT v.default_mount_permission FROM public.vfolders v
                     WHERE v.id = (pg_catalog.regexp_match(COALESCE(m.entry ->> 'vfolder_id', m.entry ->> 'vfid'),
                        '([0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12})$'))[1]::uuid
                       AND v.default_mount_permission IN ('ro', 'rw', 'wd')),
                    'ro'),
           COALESCE(m.entry ->> 'subpath', m.entry ->> 'vfsubpath')
    FROM public.deployment_revisions r
    CROSS JOIN LATERAL pg_catalog.jsonb_array_elements(r.extra_mounts) WITH ORDINALITY AS m(entry, n)
    ORDER BY r.id, m.n;
    GET DIAGNOSTICS moved = ROW_COUNT;
    SELECT pg_catalog.count(*) INTO without_permission FROM public.deployment_revisions r, pg_catalog.jsonb_array_elements(r.extra_mounts) e WHERE e ->> 'mount_perm' IS NULL;
    SELECT pg_catalog.count(*) INTO without_vfolder FROM public.deployment_revision_mounts WHERE vfolder_id IS NULL;
    RAISE NOTICE 'moved % revision mounts, % without a permission take the default of the vfolder, % have no vfolder', moved, without_permission, without_vfolder;
END
$$;
-- +goose StatementEnd

CREATE TABLE public.deployment_revision_runtime_variant_preset_values (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    deployment_revision_id uuid NOT NULL,
    runtime_variant_preset_id uuid,
    preset_target character varying(16) NOT NULL,
    value_type character varying(16) NOT NULL,
    key character varying(256) NOT NULL,
    value text NOT NULL,
    CONSTRAINT pk_deployment_revision_runtime_variant_preset_values PRIMARY KEY (id),
    CONSTRAINT uq_deployment_revision_runtime_variant_preset_values_preset UNIQUE (deployment_revision_id, runtime_variant_preset_id),
    CONSTRAINT fk_deployment_revision_runtime_variant_preset_values_revision FOREIGN KEY (deployment_revision_id)
        REFERENCES public.deployment_revisions(id) ON DELETE CASCADE,
    CONSTRAINT fk_deployment_revision_runtime_variant_preset_values_preset FOREIGN KEY (runtime_variant_preset_id)
        REFERENCES public.runtime_variant_presets(id) ON DELETE SET NULL
);

CREATE INDEX ix_deployment_revision_runtime_variant_preset_values_preset_id ON public.deployment_revision_runtime_variant_preset_values USING btree (runtime_variant_preset_id);

-- The target, type and key come from the preset row; an entry whose preset does not exist is not
-- moved, and of two entries of one preset the later one stays.
-- +goose StatementBegin
DO $$
DECLARE
    entries bigint;
    moved bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO entries
    FROM public.deployment_revisions r, pg_catalog.jsonb_array_elements(r.preset_values) AS e;

    INSERT INTO public.deployment_revision_runtime_variant_preset_values (deployment_revision_id, runtime_variant_preset_id, preset_target, value_type, key, value)
    SELECT DISTINCT ON (e.revision_id, e.variant_preset_id) e.revision_id, e.variant_preset_id, e.preset_target, e.value_type, e.key, e.value
    FROM (
        SELECT r.id AS revision_id, p.id AS variant_preset_id, p.preset_target, p.value_type, p.key, v.entry ->> 'value' AS value, v.n
        FROM public.deployment_revisions r
        CROSS JOIN LATERAL pg_catalog.jsonb_array_elements(r.preset_values) WITH ORDINALITY AS v(entry, n)
        JOIN public.runtime_variant_presets p
          ON v.entry ->> 'preset_id' ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
         AND p.id = (v.entry ->> 'preset_id')::uuid
        WHERE v.entry ->> 'value' IS NOT NULL
    ) e
    ORDER BY e.revision_id, e.variant_preset_id, e.n DESC;
    GET DIAGNOSTICS moved = ROW_COUNT;
    RAISE NOTICE 'moved % of % revision preset values, the others have no runtime variant preset or repeat one', moved, entries;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.deployment_revisions DROP COLUMN extra_mounts;
ALTER TABLE public.deployment_revisions DROP COLUMN preset_values;
ALTER TABLE public.deployment_revisions DROP COLUMN resource_group;

ALTER TABLE public.deployment_revisions ADD CONSTRAINT ck_deployment_revisions_revision_number CHECK (revision_number >= 1);
ALTER TABLE public.deployment_revisions ADD CONSTRAINT ck_deployment_revisions_cluster_size CHECK (cluster_size >= 1);
ALTER TABLE public.deployment_revisions ADD CONSTRAINT ck_deployment_revisions_termination_grace_period CHECK (termination_grace_period >= 0);
ALTER TABLE public.deployment_revisions ADD CONSTRAINT ck_deployment_revisions_model_mount_permission CHECK (model_mount_permission IN ('ro', 'rw', 'wd'));
ALTER TABLE public.deployment_revisions ADD CONSTRAINT ck_deployment_revisions_cluster_mode CHECK (cluster_mode IN ('single-node', 'multi-node'));

CREATE INDEX ix_deployment_revisions_image_id ON public.deployment_revisions USING btree (image_id);
CREATE INDEX ix_deployment_revisions_model_vfolder_id ON public.deployment_revisions USING btree (model_vfolder_id);
CREATE INDEX ix_deployment_revisions_resource_group_id ON public.deployment_revisions USING btree (resource_group_id);
CREATE INDEX ix_deployment_revisions_runtime_variant_id ON public.deployment_revisions USING btree (runtime_variant_id);
CREATE INDEX ix_deployment_revisions_revision_preset_id ON public.deployment_revisions USING btree (revision_preset_id);
CREATE INDEX ix_deployment_revisions_created_at ON public.deployment_revisions USING btree (created_at, id);
CREATE INDEX ix_deployment_revisions_revision_number ON public.deployment_revisions USING btree (revision_number, id);

-- The resource slots of a revision refer to the slot type by its id.
ALTER TABLE public.deployment_revision_resource_slots RENAME COLUMN revision_id TO deployment_revision_id;
ALTER TABLE public.deployment_revision_resource_slots RENAME CONSTRAINT fk_dr_resource_slots_revision_id_deployment_revisions TO fk_deployment_revision_resource_slots_deployment_revision_id;
ALTER TABLE public.deployment_revision_resource_slots ADD COLUMN resource_slot_type_id uuid;

UPDATE public.deployment_revision_resource_slots s
SET resource_slot_type_id = t.id
FROM public.resource_slot_types t
WHERE t.slot_name = s.slot_name;

ALTER TABLE public.deployment_revision_resource_slots ALTER COLUMN resource_slot_type_id SET NOT NULL;
ALTER TABLE public.deployment_revision_resource_slots DROP CONSTRAINT pk_deployment_revision_resource_slots;
ALTER TABLE public.deployment_revision_resource_slots DROP CONSTRAINT uq_deployment_revision_resource_slots_id;
ALTER TABLE public.deployment_revision_resource_slots DROP CONSTRAINT fk_dr_resource_slots_slot_name_resource_slot_types;
ALTER TABLE public.deployment_revision_resource_slots DROP COLUMN slot_name;
ALTER TABLE public.deployment_revision_resource_slots DROP COLUMN id;
ALTER TABLE public.deployment_revision_resource_slots ADD CONSTRAINT pk_deployment_revision_resource_slots PRIMARY KEY (deployment_revision_id, resource_slot_type_id);
ALTER TABLE public.deployment_revision_resource_slots ADD CONSTRAINT fk_deployment_revision_resource_slots_slot_type_id
    FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT;
CREATE INDEX ix_deployment_revision_resource_slots_slot_type_id ON public.deployment_revision_resource_slots USING btree (resource_slot_type_id);

-- ---------------------------------------------------------------------------------------------
-- Deployments
-- ---------------------------------------------------------------------------------------------

ALTER TABLE public.deployments ADD COLUMN domain_id uuid;
ALTER TABLE public.deployments ADD COLUMN resource_group_id uuid;
ALTER TABLE public.deployments ADD COLUMN tags character varying[] DEFAULT '{}' NOT NULL;
ALTER TABLE public.deployments ADD COLUMN desired_state character varying(16) DEFAULT 'ready' NOT NULL;
ALTER TABLE public.deployments ADD COLUMN state character varying(16);
ALTER TABLE public.deployments ADD COLUMN state_changed_at timestamp with time zone;
ALTER TABLE public.deployments ADD COLUMN force_requested_at timestamp with time zone;
ALTER TABLE public.deployments ADD COLUMN target_revision_id uuid;
ALTER TABLE public.deployments ADD COLUMN strategy character varying(64) DEFAULT 'rolling' NOT NULL;
ALTER TABLE public.deployments ADD COLUMN strategy_settings jsonb DEFAULT '{}' NOT NULL;
ALTER TABLE public.deployments ADD COLUMN deploying_timeout_seconds integer DEFAULT 7200 NOT NULL;
ALTER TABLE public.deployments ADD COLUMN agent_selection_policy character varying(16) DEFAULT 'preferred' NOT NULL;
ALTER TABLE public.deployments ADD COLUMN updated_at timestamp with time zone;
ALTER TABLE public.deployments ADD COLUMN terminated_at timestamp with time zone;

ALTER TABLE public.deployments RENAME COLUMN project TO project_id;
ALTER TABLE public.deployments RENAME COLUMN created_user TO creator_id;
ALTER TABLE public.deployments RENAME COLUMN session_owner TO owner_id;
ALTER TABLE public.deployments RENAME COLUMN replicas TO replica_count;
ALTER TABLE public.deployments RENAME COLUMN desired_replicas TO desired_replica_count;
-- A creator that does not exist is cleared below.
ALTER TABLE public.deployments ALTER COLUMN creator_id DROP NOT NULL;
ALTER TABLE public.deployments RENAME CONSTRAINT fk_deployments_project_groups TO fk_deployments_project_id_projects;

-- One statement for the whole row. A group or revision that does not exist is cleared. The target
-- revision is the one that is deploying, else the current revision of the primary group.
UPDATE public.deployments d SET
    domain_id = (SELECT dom.id FROM public.domains dom WHERE dom.name = d.domain),
    resource_group_id = (SELECT g.id FROM public.resource_groups g WHERE g.name = d.resource_group),
    creator_id = (SELECT u.id FROM public.users u WHERE u.id = d.creator_id),
    tags = CASE WHEN d.tag IS NOT NULL THEN ARRAY[d.tag] ELSE '{}' END,
    open_to_public = COALESCE(d.open_to_public, false),
    primary_replica_group_id = (SELECT g.id FROM public.replica_groups g WHERE g.id = d.primary_replica_group_id),
    -- main names the primary group as the target of a rolling deploy; here a target is a second group.
    target_replica_group_id = (SELECT g.id FROM public.replica_groups g
        WHERE g.id = d.target_replica_group_id AND g.id IS DISTINCT FROM d.primary_replica_group_id),
    target_revision_id = CASE WHEN d.lifecycle_stage = 'deploying' THEN COALESCE(
        (SELECT r.id FROM public.deployment_revisions r WHERE r.id = d.deploying_revision_id),
        (SELECT g.current_revision_id FROM public.replica_groups g WHERE g.id = d.primary_replica_group_id)) END,
    state = CASE d.lifecycle_stage
        WHEN 'pending' THEN CASE WHEN EXISTS (SELECT 1 FROM public.deployment_revisions r WHERE r.deployment_id = d.id) THEN 'ready' ELSE 'pending' END
        WHEN 'created' THEN CASE WHEN EXISTS (SELECT 1 FROM public.deployment_revisions r WHERE r.deployment_id = d.id) THEN 'ready' ELSE 'pending' END
        WHEN 'scaling' THEN 'ready'
        WHEN 'ready' THEN 'ready'
        WHEN 'deploying' THEN CASE WHEN d.sub_step = 'deploying_rolling_back' THEN 'rolling_back' ELSE 'deploying' END
        WHEN 'destroying' THEN 'terminating'
        WHEN 'destroyed' THEN CASE WHEN EXISTS (SELECT 1 FROM public.replicas x WHERE x.endpoint = d.id AND x.status NOT IN ('terminated', 'failed_to_start'))
            THEN 'terminating' ELSE 'terminated' END
    END,
    desired_state = CASE WHEN d.lifecycle_stage IN ('destroying', 'destroyed') THEN 'terminated' ELSE 'ready' END,
    state_changed_at = COALESCE(d.destroyed_at, d.created_at),
    updated_at = COALESCE(d.destroyed_at, d.created_at),
    strategy = COALESCE((SELECT pg_catalog.lower(p.strategy) FROM public.deployment_policies p WHERE p.endpoint = d.id), 'rolling'),
    strategy_settings = COALESCE((SELECT pg_catalog.jsonb_strip_nulls(p.strategy_spec) FROM public.deployment_policies p WHERE p.endpoint = d.id), '{}'),
    deploying_timeout_seconds = COALESCE((d.options #>> '{handler_options,default,timeout}')::numeric::integer, 7200),
    agent_selection_policy = pg_catalog.lower(COALESCE(d.options ->> 'agent_selection_policy', 'preferred'));

-- A terminated deployment has the time it ended and no replica group; one that has not ended
-- changed its state now.
UPDATE public.deployments SET terminated_at = COALESCE(destroyed_at, pg_catalog.now()),
    primary_replica_group_id = NULL, target_replica_group_id = NULL
WHERE state = 'terminated';
UPDATE public.deployments SET state_changed_at = pg_catalog.now() WHERE state <> 'terminated';

ALTER TABLE public.deployments ALTER COLUMN domain_id SET NOT NULL;
ALTER TABLE public.deployments ALTER COLUMN resource_group_id SET NOT NULL;
ALTER TABLE public.deployments ALTER COLUMN state SET NOT NULL;
ALTER TABLE public.deployments ALTER COLUMN state_changed_at SET NOT NULL;
ALTER TABLE public.deployments ALTER COLUMN updated_at SET NOT NULL;
ALTER TABLE public.deployments ALTER COLUMN open_to_public SET NOT NULL;

ALTER TABLE public.deployments DROP COLUMN domain;
ALTER TABLE public.deployments DROP COLUMN resource_group;
ALTER TABLE public.deployments DROP COLUMN lifecycle_stage;
ALTER TABLE public.deployments DROP COLUMN scaling_state;
ALTER TABLE public.deployments DROP COLUMN sub_step;
ALTER TABLE public.deployments DROP COLUMN retries;
ALTER TABLE public.deployments DROP COLUMN tag;
ALTER TABLE public.deployments DROP COLUMN destroyed_at;
ALTER TABLE public.deployments DROP COLUMN deploying_revision_id;
ALTER TABLE public.deployments DROP COLUMN options;

DROP TABLE public.deployment_policies;
-- +goose StatementBegin
DO $$
DECLARE
    dropped bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO dropped FROM public.deployment_auto_scaling_policies;
    RAISE NOTICE 'dropped % deployment auto scaling policies; the auto scaling rules are moved on their own', dropped;
END
$$;
-- +goose StatementEnd
DROP TABLE public.deployment_auto_scaling_policies;

ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE RESTRICT;
ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE RESTRICT;
ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_creator_id_users FOREIGN KEY (creator_id) REFERENCES public.users(id) ON DELETE SET NULL;
ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_owner_id_users FOREIGN KEY (owner_id) REFERENCES public.users(id) ON DELETE RESTRICT;

ALTER TABLE public.deployments ADD CONSTRAINT uq_deployments_primary_replica_group_id UNIQUE (primary_replica_group_id);
ALTER TABLE public.deployments ADD CONSTRAINT uq_deployments_target_replica_group_id UNIQUE (target_replica_group_id);
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_desired_state CHECK (desired_state IN ('ready', 'terminated'));
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_state CHECK (state IN ('pending', 'deploying', 'rolling_back', 'ready', 'terminating', 'terminated'));
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_replica_count CHECK (replica_count >= 0);
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_desired_replica_count CHECK (desired_replica_count >= 0);
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_revision_history_limit CHECK (revision_history_limit > 0);
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_deploying_timeout_seconds CHECK (deploying_timeout_seconds > 0);
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_terminated_at CHECK ((state = 'terminated') = (terminated_at IS NOT NULL));
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_strategy_settings_object CHECK (pg_catalog.jsonb_typeof(strategy_settings) = 'object');
ALTER TABLE public.deployments ADD CONSTRAINT ck_deployments_strategy_settings_size CHECK (pg_catalog.octet_length(strategy_settings::text) <= 8192);

CREATE INDEX ix_deployments_project_id_created_at ON public.deployments USING btree (project_id, created_at, id);
CREATE INDEX ix_deployments_domain_id ON public.deployments USING btree (domain_id);
CREATE INDEX ix_deployments_resource_group_id ON public.deployments USING btree (resource_group_id);
CREATE INDEX ix_deployments_owner_id ON public.deployments USING btree (owner_id);
CREATE INDEX ix_deployments_creator_id ON public.deployments USING btree (creator_id);
CREATE INDEX ix_deployments_target_revision_id ON public.deployments USING btree (target_revision_id);
CREATE INDEX ix_deployments_name ON public.deployments USING btree (name, id);
CREATE INDEX ix_deployments_state ON public.deployments USING btree (state, id);
CREATE INDEX ix_deployments_created_at ON public.deployments USING btree (created_at, id);
CREATE INDEX ix_deployments_updated_at ON public.deployments USING btree (updated_at, id);
CREATE INDEX ix_deployments_terminated_at ON public.deployments USING btree (terminated_at, id);
CREATE INDEX ix_deployments_strategy_settings ON public.deployments USING gin (strategy_settings jsonb_path_ops);
CREATE INDEX ix_deployments_tags ON public.deployments USING gin (tags);
CREATE INDEX ix_deployments_not_terminated ON public.deployments USING btree (id) WHERE state <> 'terminated';

-- ---------------------------------------------------------------------------------------------
-- Replicas
-- ---------------------------------------------------------------------------------------------

-- A finished replica without a replica group is deleted, an unfinished one takes the primary
-- group of its deployment.
-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM public.replicas WHERE replica_group_id IS NULL AND status IN ('terminated', 'failed_to_start');
    GET DIAGNOSTICS removed = ROW_COUNT;
    RAISE NOTICE 'deleted % finished replicas without a replica group', removed;
END
$$;
-- +goose StatementEnd

UPDATE public.replicas r SET replica_group_id = d.primary_replica_group_id
FROM public.deployments d
WHERE d.id = r.endpoint AND r.replica_group_id IS NULL;

ALTER TABLE public.replicas RENAME COLUMN endpoint TO deployment_id;
ALTER TABLE public.replicas RENAME COLUMN revision TO revision_id;
ALTER TABLE public.replicas RENAME COLUMN traffic_status TO traffic;
ALTER TABLE public.replicas ADD COLUMN state character varying(16);
ALTER TABLE public.replicas ADD COLUMN state_changed_at timestamp with time zone;

-- replicas.session stays: the migration that follows the session schema reads it, sets the state
-- of a replica whose session has not ended and drops the column.
UPDATE public.replicas r SET
    state = CASE r.status
        WHEN 'provisioning' THEN CASE WHEN r.sub_status = 'warming_up' THEN 'running' ELSE 'creating' END
        WHEN 'running' THEN 'running'
        WHEN 'terminating' THEN 'terminating'
        WHEN 'terminated' THEN 'terminated'
        WHEN 'failed_to_start' THEN 'terminated'
    END,
    state_changed_at = CASE WHEN r.status IN ('terminated', 'failed_to_start') THEN r.updated_at ELSE pg_catalog.now() END;

-- Only a replica that serves traffic in main keeps it: one that is warming up does not yet.
UPDATE public.replicas SET traffic = 'inactive' WHERE status <> 'running';

ALTER TABLE public.replicas ALTER COLUMN state SET NOT NULL;
ALTER TABLE public.replicas ALTER COLUMN state_changed_at SET NOT NULL;
ALTER TABLE public.replicas ALTER COLUMN replica_group_id SET NOT NULL;

ALTER TABLE public.replicas DROP COLUMN session_owner;
ALTER TABLE public.replicas DROP COLUMN domain;
ALTER TABLE public.replicas DROP COLUMN project;
ALTER TABLE public.replicas DROP COLUMN status;
ALTER TABLE public.replicas DROP COLUMN sub_status;
ALTER TABLE public.replicas DROP COLUMN health_status;
ALTER TABLE public.replicas DROP COLUMN health_check;
ALTER TABLE public.replicas DROP COLUMN termination_grace_period;
ALTER TABLE public.replicas DROP COLUMN replica_host;
ALTER TABLE public.replicas DROP COLUMN replica_port;
ALTER TABLE public.replicas DROP COLUMN weight;
ALTER TABLE public.replicas DROP COLUMN traffic_ratio;
ALTER TABLE public.replicas DROP COLUMN error_data;

ALTER TABLE public.replicas ALTER COLUMN traffic TYPE character varying(16);
ALTER TABLE public.replicas ALTER COLUMN traffic SET DEFAULT 'inactive';

ALTER TABLE public.replicas RENAME CONSTRAINT fk_replicas_endpoint_endpoints TO fk_replicas_deployment_id_deployments;
ALTER TABLE public.replicas DROP CONSTRAINT fk_replicas_replica_group_id_replica_groups;
ALTER TABLE public.replicas ADD CONSTRAINT fk_replicas_replica_group_id_replica_groups FOREIGN KEY (replica_group_id) REFERENCES public.replica_groups(id) ON DELETE CASCADE;
-- revision_id was NOT NULL and had no foreign key: a revision that does not exist leaves NULL.
ALTER TABLE public.replicas ALTER COLUMN revision_id DROP NOT NULL;
UPDATE public.replicas r SET revision_id = NULL
WHERE NOT EXISTS (SELECT 1 FROM public.deployment_revisions v WHERE v.id = r.revision_id);
ALTER TABLE public.replicas ADD CONSTRAINT fk_replicas_revision_id_deployment_revisions FOREIGN KEY (revision_id) REFERENCES public.deployment_revisions(id) ON DELETE SET NULL;
ALTER TABLE public.replicas ADD CONSTRAINT ck_replicas_state CHECK (state IN ('creating', 'running', 'terminating', 'terminated'));
ALTER TABLE public.replicas ADD CONSTRAINT ck_replicas_traffic CHECK (traffic IN ('active', 'inactive'));
ALTER TABLE public.replicas ADD CONSTRAINT ck_replicas_traffic_running CHECK (traffic = 'inactive' OR state = 'running');


DROP INDEX public.ix_replicas_replica_group_id;
CREATE INDEX ix_replicas_deployment_id ON public.replicas USING btree (deployment_id);
CREATE INDEX ix_replicas_replica_group_id_state ON public.replicas USING btree (replica_group_id, state);
CREATE INDEX ix_replicas_revision_id ON public.replicas USING btree (revision_id);
CREATE INDEX ix_replicas_created_at ON public.replicas USING btree (created_at, id);
CREATE INDEX ix_replicas_updated_at ON public.replicas USING btree (updated_at, id);
CREATE INDEX ix_replicas_not_terminated ON public.replicas USING btree (id) WHERE state <> 'terminated';

-- ---------------------------------------------------------------------------------------------
-- Access tokens, auto scaling rules and designated agents
-- ---------------------------------------------------------------------------------------------

-- The tokens are JWTs signed with a key of the App Proxy. Their SHA-256 hash and exp are kept for a
-- later migration to make access tokens of; the tokens themselves are not. A token that the App Proxy
-- of main rejects, or one anyone can sign (an example jwt_secret), is left out and counted. No
-- message holds a token.
CREATE TABLE public.v1_access_token_hashes (
    deployment_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    expires_at timestamp with time zone,
    CONSTRAINT pk_v1_access_token_hashes PRIMARY KEY (deployment_id, token_hash),
    CONSTRAINT ck_v1_access_token_hashes_token_hash CHECK (pg_catalog.octet_length(token_hash) = 32),
    CONSTRAINT fk_v1_access_token_hashes_deployment_id_deployments FOREIGN KEY (deployment_id)
        REFERENCES public.deployments(id) ON DELETE CASCADE
);

-- HMAC-SHA256 (RFC 2104) without pgcrypto: hmac_pad makes the inner (54) and outer (92) block of a
-- key once, so that a token costs two hashes.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.hmac_pad(key bytea, fill integer) RETURNS bytea
    LANGUAGE plpgsql IMMUTABLE STRICT
    AS $$
DECLARE
    block bytea := key;
    pad bytea;
BEGIN
    IF pg_catalog.octet_length(block) > 64 THEN
        block := pg_catalog.sha256(block);
    END IF;
    block := block || pg_catalog.decode(pg_catalog.repeat('00', 64 - pg_catalog.octet_length(block)), 'hex');
    pad := block;
    FOR i IN 0..63 LOOP
        pad := pg_catalog.set_byte(pad, i, pg_catalog.get_byte(block, i) # fill);
    END LOOP;
    RETURN pad;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pg_temp.hmac_sha256(inner_pad bytea, outer_pad bytea, message bytea) RETURNS bytea
    LANGUAGE sql IMMUTABLE STRICT
    AS $$ SELECT pg_catalog.sha256(outer_pad || pg_catalog.sha256(inner_pad || message)) $$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION pg_temp.base64url_decode(part text) RETURNS bytea
    LANGUAGE plpgsql IMMUTABLE STRICT
    AS $$
DECLARE
    bare text := pg_catalog.rtrim(part, '=');
BEGIN
    RETURN pg_catalog.decode(pg_catalog.translate(bare, '-_', '+/')
        || pg_catalog.repeat('=', (4 - pg_catalog.length(bare) % 4) % 4), 'base64');
END
$$;
-- +goose StatementEnd

-- read_jwt gives the parts of a compact JWS, and NULL in every column for any other value. It
-- catches every error: the message of one could hold a part of the token.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.read_jwt(token text, OUT alg text, OUT signed bytea, OUT signature bytea, OUT expires_at timestamptz)
    LANGUAGE plpgsql STABLE
    AS $$
DECLARE
    parts text[];
    header jsonb;
    claims jsonb;
BEGIN
    IF token !~ '^[A-Za-z0-9_-]+={0,2}\.[A-Za-z0-9_-]+={0,2}\.[A-Za-z0-9_-]+={0,2}$' THEN
        RETURN;
    END IF;
    parts := pg_catalog.string_to_array(token, '.');
    header := pg_catalog.convert_from(pg_temp.base64url_decode(parts[1]), 'UTF8')::jsonb;
    claims := pg_catalog.convert_from(pg_temp.base64url_decode(parts[2]), 'UTF8')::jsonb;
    IF pg_catalog.jsonb_typeof(header) <> 'object' OR pg_catalog.jsonb_typeof(claims) <> 'object'
        OR (claims ? 'exp' AND pg_catalog.jsonb_typeof(claims -> 'exp') <> 'number') THEN
        RETURN;
    END IF;
    expires_at := pg_catalog.to_timestamp((claims ->> 'exp')::double precision);
    signature := pg_temp.base64url_decode(parts[3]);
    signed := pg_catalog.convert_to(parts[1] || '.' || parts[2], 'UTF8');
    alg := COALESCE(header ->> 'alg', '');
EXCEPTION WHEN OTHERS THEN
    alg := NULL;
    signed := NULL;
    signature := NULL;
    expires_at := NULL;
END
$$;
-- +goose StatementEnd

-- The example values of jwt_secret are the ones in the configuration samples of main.
-- +goose StatementBegin
DO $$
DECLARE
    malformed bigint;
    other_alg bigint;
    example bigint;
    expired bigint;
    repeated bigint;
    stored bigint;
BEGIN
    WITH pads AS MATERIALIZED (
        SELECT pg_temp.hmac_pad(pg_catalog.convert_to(e.secret, 'UTF8'), 54) AS inner_pad,
               pg_temp.hmac_pad(pg_catalog.convert_to(e.secret, 'UTF8'), 92) AS outer_pad
        FROM (VALUES ('some_jwt_secret'), ('JWT_SECRET')) AS e(secret)
    ), judged AS MATERIALIZED (
        SELECT t.endpoint AS deployment_id,
            pg_catalog.sha256(pg_catalog.convert_to(t.token, 'UTF8')) AS token_hash,
            j.expires_at,
            CASE
                WHEN j.alg IS NULL THEN 'malformed'
                WHEN j.alg <> 'HS256' THEN 'other_alg'
                WHEN EXISTS (SELECT 1 FROM pads p
                    WHERE pg_temp.hmac_sha256(p.inner_pad, p.outer_pad, j.signed) = j.signature) THEN 'example'
                WHEN j.expires_at <= pg_catalog.now() THEN 'expired'
                ELSE 'kept'
            END AS verdict
        FROM public.endpoint_tokens t CROSS JOIN LATERAL pg_temp.read_jwt(t.token) j
    ), inserted AS (
        -- One token has one exp, so the rows of a repeated token are the same.
        INSERT INTO public.v1_access_token_hashes (deployment_id, token_hash, expires_at)
        SELECT DISTINCT deployment_id, token_hash, expires_at FROM judged WHERE verdict = 'kept'
        RETURNING 1
    )
    SELECT pg_catalog.count(*) FILTER (WHERE verdict = 'malformed'),
        pg_catalog.count(*) FILTER (WHERE verdict = 'other_alg'),
        pg_catalog.count(*) FILTER (WHERE verdict = 'example'),
        pg_catalog.count(*) FILTER (WHERE verdict = 'expired'),
        pg_catalog.count(*) FILTER (WHERE verdict = 'kept') - (SELECT pg_catalog.count(*) FROM inserted),
        (SELECT pg_catalog.count(*) FROM inserted)
    INTO malformed, other_alg, example, expired, repeated, stored
    FROM judged;
    RAISE NOTICE 'kept the hash and expiry of % access tokens', stored;
    RAISE NOTICE 'left out % access tokens that are not a JWT', malformed;
    RAISE NOTICE 'left out % access tokens that are not signed with HS256', other_alg;
    RAISE NOTICE 'left out % access tokens signed with an example jwt_secret, anyone can make them', example;
    RAISE NOTICE 'left out % expired access tokens', expired;
    RAISE NOTICE 'left out % repeated access tokens', repeated;
END
$$;
-- +goose StatementEnd

DROP FUNCTION pg_temp.read_jwt(text);
DROP FUNCTION pg_temp.base64url_decode(text);
DROP FUNCTION pg_temp.hmac_sha256(bytea, bytea, bytea);
DROP FUNCTION pg_temp.hmac_pad(bytea, integer);

DROP TABLE public.endpoint_tokens;

CREATE TABLE public.deployment_access_tokens (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    deployment_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    expires_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_deployment_access_tokens PRIMARY KEY (id),
    CONSTRAINT uq_deployment_access_tokens_token_hash UNIQUE (token_hash),
    CONSTRAINT ck_deployment_access_tokens_token_hash CHECK (pg_catalog.octet_length(token_hash) = 32),
    CONSTRAINT fk_deployment_access_tokens_deployment_id_deployments FOREIGN KEY (deployment_id)
        REFERENCES public.deployments(id) ON DELETE CASCADE
);

CREATE INDEX ix_deployment_access_tokens_deployment_id ON public.deployment_access_tokens USING btree (deployment_id);
CREATE INDEX ix_deployment_access_tokens_expires_at ON public.deployment_access_tokens USING btree (expires_at);

-- The rules: a KERNEL rule of the CPU, memory or GPU utilization points to the preset of that
-- utilization (the average over the kernels of the deployment), a PROMETHEUS rule keeps its preset.
ALTER TABLE public.endpoint_auto_scaling_rules RENAME TO deployment_auto_scaling_rules;
ALTER TABLE public.deployment_auto_scaling_rules RENAME COLUMN endpoint TO deployment_id;
ALTER TABLE public.deployment_auto_scaling_rules RENAME COLUMN prometheus_query_preset_id TO metric_preset_id;
ALTER TABLE public.deployment_auto_scaling_rules RENAME CONSTRAINT pk_endpoint_auto_scaling_rules TO pk_deployment_auto_scaling_rules;
ALTER TABLE public.deployment_auto_scaling_rules RENAME CONSTRAINT fk_endpoint_auto_scaling_rules_endpoint_endpoints TO fk_deployment_auto_scaling_rules_deployment_id_deployments;
ALTER TABLE public.deployment_auto_scaling_rules DROP CONSTRAINT fk_endpoint_auto_scaling_rules_prometheus_query_preset__dc1c;
ALTER TABLE public.deployment_auto_scaling_rules ADD COLUMN updated_at timestamp with time zone;
ALTER TABLE public.deployment_auto_scaling_rules ADD COLUMN min_threshold_value numeric;
ALTER TABLE public.deployment_auto_scaling_rules ADD COLUMN max_threshold_value numeric;

UPDATE public.deployment_auto_scaling_rules r SET
    metric_preset_id = CASE
        WHEN pg_catalog.lower(r.metric_source) = 'kernel' THEN CASE r.metric_name
            WHEN 'cpu_util' THEN 'b50aa296-5077-475d-bedc-9a2933bd8678'::uuid
            WHEN 'mem' THEN '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be'::uuid
            WHEN 'cuda_util' THEN 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94'::uuid
        END
        ELSE r.metric_preset_id
    END,
    min_threshold_value = r.min_threshold::numeric,
    max_threshold_value = r.max_threshold::numeric,
    updated_at = r.created_at;

ALTER TABLE public.deployment_auto_scaling_rules DROP COLUMN min_threshold;
ALTER TABLE public.deployment_auto_scaling_rules DROP COLUMN max_threshold;
ALTER TABLE public.deployment_auto_scaling_rules DROP COLUMN metric_source;
ALTER TABLE public.deployment_auto_scaling_rules DROP COLUMN metric_name;
ALTER TABLE public.deployment_auto_scaling_rules RENAME COLUMN min_threshold_value TO min_threshold;
ALTER TABLE public.deployment_auto_scaling_rules RENAME COLUMN max_threshold_value TO max_threshold;
ALTER TABLE public.deployment_auto_scaling_rules ALTER COLUMN metric_preset_id SET NOT NULL;
ALTER TABLE public.deployment_auto_scaling_rules ALTER COLUMN updated_at SET NOT NULL;
ALTER TABLE public.deployment_auto_scaling_rules ALTER COLUMN updated_at SET DEFAULT now();
ALTER TABLE public.deployment_auto_scaling_rules ADD CONSTRAINT fk_deployment_auto_scaling_rules_metric_preset_id_presets
    FOREIGN KEY (metric_preset_id) REFERENCES public.metric_presets(id) ON DELETE RESTRICT;
ALTER TABLE public.deployment_auto_scaling_rules ADD CONSTRAINT ck_deployment_auto_scaling_rules_step_size CHECK (step_size >= 1);
ALTER TABLE public.deployment_auto_scaling_rules ADD CONSTRAINT ck_deployment_auto_scaling_rules_cooldown_seconds CHECK (cooldown_seconds >= 1);
ALTER TABLE public.deployment_auto_scaling_rules ADD CONSTRAINT ck_deployment_auto_scaling_rules_threshold CHECK (min_threshold IS NOT NULL OR max_threshold IS NOT NULL);
CREATE INDEX ix_deployment_auto_scaling_rules_deployment_id ON public.deployment_auto_scaling_rules USING btree (deployment_id);

-- The designated agents.
ALTER TABLE public.deployment_designated_agents RENAME TO agent_deployment_relations;
ALTER TABLE public.agent_deployment_relations RENAME COLUMN endpoint_id TO deployment_id;
ALTER TABLE public.agent_deployment_relations RENAME COLUMN agent_uuid TO agent_id;
ALTER TABLE public.agent_deployment_relations RENAME CONSTRAINT fk_deployment_designated_agents_agent_uuid_agents TO fk_agent_deployment_relations_agent_id_agents;
ALTER TABLE public.agent_deployment_relations RENAME CONSTRAINT fk_deployment_designated_agents_endpoint_id_endpoints TO fk_agent_deployment_relations_deployment_id_deployments;
ALTER INDEX public.ix_deployment_designated_agents_agent_uuid RENAME TO ix_agent_deployment_relations_agent_id;
ALTER TABLE public.agent_deployment_relations DROP CONSTRAINT pk_deployment_designated_agents;
ALTER TABLE public.agent_deployment_relations ADD CONSTRAINT pk_agent_deployment_relations PRIMARY KEY (agent_id, deployment_id);
CREATE INDEX ix_agent_deployment_relations_deployment_id ON public.agent_deployment_relations USING btree (deployment_id);

-- ---------------------------------------------------------------------------------------------
-- The references that close the cycle of deployments, replica groups and revisions. Their rule
-- is NO ACTION: a statement that deletes a deployment deletes them all in one statement.
-- ---------------------------------------------------------------------------------------------

ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_target_revision_id_deployment_revisions
    FOREIGN KEY (target_revision_id) REFERENCES public.deployment_revisions(id);
ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_primary_replica_group_id_replica_groups
    FOREIGN KEY (primary_replica_group_id) REFERENCES public.replica_groups(id);
ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_target_replica_group_id_replica_groups
    FOREIGN KEY (target_replica_group_id) REFERENCES public.replica_groups(id);
ALTER TABLE public.replica_groups ADD CONSTRAINT fk_replica_groups_current_revision_id_deployment_revisions
    FOREIGN KEY (current_revision_id) REFERENCES public.deployment_revisions(id);
ALTER TABLE public.replica_groups ADD CONSTRAINT fk_replica_groups_target_revision_id_deployment_revisions
    FOREIGN KEY (target_revision_id) REFERENCES public.deployment_revisions(id);

DROP FUNCTION pg_temp.fail_on_rows(text, text);
