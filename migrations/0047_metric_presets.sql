-- The metric presets (BEP-1097): the tables take their v2 names, options becomes the two label
-- columns, a preset has a target type, and the label names that identify an entity start with
-- `backendai_`. The graph rows of the old entity types move to the new ones, and the three
-- deployment presets that replace the KERNEL auto scaling rules are added.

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

-- A label of main under its new name. The labels of a model service metric (vLLM and the like) are
-- `project` and `session_owner`; a container metric has no such label, so they are left alone there.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.new_label(label text, model_service boolean) RETURNS text
    LANGUAGE sql IMMUTABLE
    AS $$
    SELECT CASE
        WHEN label = 'session_id' THEN 'backendai_session_id'
        WHEN label = 'user_id' THEN 'backendai_user_id'
        WHEN label = 'project_id' THEN 'backendai_project_id'
        WHEN label = 'kernel_id' THEN 'backendai_kernel_id'
        WHEN label = 'deployment_id' THEN 'backendai_deployment_id'
        WHEN label = 'agent_id' THEN 'backendai_agent_id'
        WHEN model_service AND label = 'project' THEN 'backendai_project_id'
        WHEN model_service AND label = 'session_owner' THEN 'backendai_user_id'
        ELSE label
    END
$$;
-- +goose StatementEnd

SELECT pg_temp.fail_on_rows('metric presets whose options are not an object of the string arrays filter_labels and group_labels', $q$
    SELECT id, name FROM public.metric_presets
    WHERE (pg_catalog.jsonb_typeof(options) = 'object'
        AND pg_catalog.jsonb_typeof(options -> 'filter_labels') = 'array'
        AND pg_catalog.jsonb_typeof(options -> 'group_labels') = 'array'
        AND NOT pg_catalog.jsonb_path_exists(options -> 'filter_labels', '$[*] ? (@.type() != "string")')
        AND NOT pg_catalog.jsonb_path_exists(options -> 'group_labels', '$[*] ? (@.type() != "string")')) IS NOT TRUE
$q$);

SELECT pg_temp.fail_on_rows('metric presets whose query_template names an old label (session_id, user_id, project_id, kernel_id, deployment_id, agent_id, session_owner)', $q$
    SELECT id, name FROM public.metric_presets
    WHERE query_template ~ '\m(session_id|user_id|project_id|kernel_id|deployment_id|agent_id|session_owner)\M'
$q$);

SELECT pg_temp.fail_on_rows('model service metric presets whose query_template names the old label project', $q$
    SELECT m.id, m.name FROM public.metric_presets m
    WHERE m.query_template ~ '\mproject\M'
        AND (m.options -> 'filter_labels' ?| ARRAY['deployment_id', 'session_owner']
            OR m.options -> 'group_labels' ?| ARRAY['deployment_id', 'session_owner']
            OR EXISTS (SELECT 1 FROM public.prometheus_query_preset_categories c WHERE c.id = m.category_id AND c.name = 'vllm-inference'))
$q$);

SELECT pg_temp.fail_on_rows('metric presets whose query_template has an old placeholder', $q$
    SELECT id, name FROM public.metric_presets
    WHERE pg_catalog.regexp_replace(query_template, '\$\{\{\s*(labels|window|group_by)\s*\}\}', '', 'g') ~ '\{\s*(labels|window|group_by)\s*\}|\{\{\{'
$q$);

SELECT pg_temp.fail_on_rows('metric presets with a negative rank', $q$
    SELECT id, name FROM public.metric_presets WHERE rank < 0
$q$);

-- Names. The foreign key of metric_presets follows the new table name.
ALTER TABLE public.prometheus_query_preset_categories RENAME TO metric_preset_categories;
ALTER TABLE public.metric_preset_categories RENAME CONSTRAINT pk_prometheus_query_preset_categories TO pk_metric_preset_categories;
ALTER TABLE public.metric_preset_categories RENAME CONSTRAINT uq_prometheus_query_preset_categories_name TO uq_metric_preset_categories_name;
ALTER TABLE public.metric_presets RENAME CONSTRAINT fk_metric_presets_category_id_prometheus_quer_8a51 TO fk_metric_presets_category_id_metric_preset_categories;

-- target_type: a preset with a session, kernel or deployment label is a session metric, one with
-- an agent label and none of those is a node metric. The others stay without a type.
ALTER TABLE public.metric_presets ADD COLUMN target_type character varying(32);
ALTER TABLE public.metric_presets ADD COLUMN filter_labels text[] DEFAULT '{}' NOT NULL;
ALTER TABLE public.metric_presets ADD COLUMN group_labels text[] DEFAULT '{}' NOT NULL;

-- A model service metric is one of a model service exporter (vLLM and the like): the preset is in the
-- vllm-inference category or has the label deployment_id or session_owner. A metric name with a colon and
-- no such label (a recording rule) is left alone.
UPDATE public.metric_presets p SET
    target_type = CASE
        WHEN p.options -> 'filter_labels' ?| ARRAY['kernel_id', 'session_id', 'deployment_id'] THEN 'session'
        WHEN p.options -> 'filter_labels' ? 'agent_id' THEN 'agent'
    END,
    filter_labels = ARRAY(
        SELECT pg_temp.new_label(l, ms.is_model_service)
        FROM pg_catalog.jsonb_array_elements_text(p.options -> 'filter_labels') WITH ORDINALITY AS e(l, n) ORDER BY n),
    group_labels = ARRAY(
        SELECT pg_temp.new_label(l, ms.is_model_service)
        FROM pg_catalog.jsonb_array_elements_text(p.options -> 'group_labels') WITH ORDINALITY AS e(l, n) ORDER BY n)
FROM (
    SELECT m.id, (m.options -> 'filter_labels' ?| ARRAY['deployment_id', 'session_owner']
            OR m.options -> 'group_labels' ?| ARRAY['deployment_id', 'session_owner']
            OR EXISTS (SELECT 1 FROM public.metric_preset_categories c WHERE c.id = m.category_id AND c.name = 'vllm-inference')) AS is_model_service
    FROM public.metric_presets m
) AS ms
WHERE ms.id = p.id;

ALTER TABLE public.metric_presets DROP COLUMN options;

-- The presets main ships carry the labels of the resource group and the kernel (BEP-1097).
UPDATE public.metric_presets SET
    filter_labels = filter_labels || ARRAY(SELECT l FROM unnest(ARRAY['backendai_resource_group_id', 'backendai_kernel_id']) AS l WHERE NOT l = ANY (filter_labels)),
    group_labels = group_labels || ARRAY(SELECT l FROM unnest(ARRAY['backendai_resource_group_id', 'backendai_kernel_id']) AS l WHERE NOT l = ANY (group_labels))
WHERE id IN (
    '2f0634e3-a976-4eeb-ba01-1e1829965453',
    '52ca4304-4f61-414c-a69f-66a70b25a637',
    '0520d769-0240-46db-a8ac-e557f7739d56',
    '2a0939c6-b634-4f1e-ac8c-8738d7bbc244',
    '598d0148-c3d5-4282-b31c-ea05e7fca98c',
    'baf09246-9bbd-4368-91fd-76c6f97233d4',
    '00c6467d-58da-4285-9166-fa36404f2012',
    '4bed8110-4718-4300-a39d-d64a25e6aa6e',
    'aab38882-1c45-40ae-bd71-d60e20a76849',
    '73f67248-497b-4794-a71a-562fcebc248a',
    '4b4cf413-c00a-464d-8694-ab0de1eb0d6d',
    '0a4762f4-1eb9-46ff-96f2-ffaadcfc4957',
    '119da10b-23df-4579-8c8b-d6bff18ee1b8',
    'c658562f-6740-4347-ad1a-42bb76a848c9',
    '106513b9-0a8b-4b07-9820-4ce541441509',
    '0d8023df-807b-4fe1-953a-6bfb3870a9e4',
    '8d97af1c-67d5-4ef6-af30-3cfe4689dc99',
    '234c0e84-fe6f-46ec-87b9-d177cb1c9b85',
    '40b3b678-ab2a-4dcc-9045-120bd208a19f',
    '537ffea7-dc84-457e-b663-52e21be34085'
) OR (
    -- main added these two without an id on a database built by alembic, so their ids differ: they are the
    -- presets of these names and this metric in the container category.
    name IN ('Per-Kernel Resource Metric — Instant Value (sum)', 'Per-Kernel Resource Metric — 5-Minute Rate (sum)')
    AND metric_name = 'backendai_container_utilization'
    AND category_id IN (SELECT c.id FROM public.metric_preset_categories c WHERE c.name = 'container')
);

-- An auto scaling rule can point to a session preset only. A preset without a type that a rule
-- uses becomes a session preset; a rule on an agent preset is reported.
UPDATE public.metric_presets SET target_type = 'session'
WHERE target_type IS NULL AND id IN (SELECT prometheus_query_preset_id FROM public.endpoint_auto_scaling_rules WHERE prometheus_query_preset_id IS NOT NULL);

-- +goose StatementBegin
DO $$
DECLARE
    p record;
BEGIN
    FOR p IN
        SELECT DISTINCT m.id, m.name FROM public.metric_presets m
        JOIN public.endpoint_auto_scaling_rules r ON r.prometheus_query_preset_id = m.id
        WHERE m.target_type = 'agent'
    LOOP
        RAISE NOTICE 'the metric preset % (%) is of the target type agent and an auto scaling rule uses it', p.id, p.name;
    END LOOP;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.metric_presets ADD CONSTRAINT ck_metric_presets_rank CHECK (rank >= 0);
CREATE INDEX ix_metric_presets_created_at ON public.metric_presets USING btree (created_at, id);
CREATE INDEX ix_metric_presets_category_id ON public.metric_presets USING btree (category_id);
CREATE INDEX ix_metric_presets_rank ON public.metric_presets USING btree (rank, id);
CREATE INDEX ix_metric_preset_categories_created_at ON public.metric_preset_categories USING btree (created_at, id);

-- The entity type of the graph and permission rows. A share refers to the node by its type and id
-- with no ON UPDATE, so the node is not updated: a node of the new type is added, the edges, shares,
-- roles, labels and fields move to it, and the node of the old type is deleted.
CREATE TEMPORARY TABLE pg_temp.moved_nodes (old_id uuid NOT NULL, new_id uuid NOT NULL DEFAULT public.uuid_generate_v7(), old_type text NOT NULL, new_type text NOT NULL, entity_id uuid NOT NULL);

INSERT INTO pg_temp.moved_nodes (old_id, old_type, new_type, entity_id)
SELECT id, entity_type, CASE entity_type WHEN 'prometheus_query_preset' THEN 'metric_preset' ELSE 'metric_preset_category' END, entity_id
FROM public.virtual_entities WHERE entity_type IN ('prometheus_query_preset', 'prometheus_query_preset_category');

INSERT INTO public.virtual_entities (id, entity_type, entity_id, created_at)
SELECT m.new_id, m.new_type, m.entity_id, v.created_at FROM pg_temp.moved_nodes m JOIN public.virtual_entities v ON v.id = m.old_id;

UPDATE public.entity_memberships e SET virtual_entity_id = m.new_id FROM pg_temp.moved_nodes m WHERE e.virtual_entity_id = m.old_id;
UPDATE public.entity_memberships e SET member_entity_id = m.new_id FROM pg_temp.moved_nodes m WHERE e.member_entity_id = m.old_id;
UPDATE public.scope_bindings b SET virtual_entity_id = m.new_id FROM pg_temp.moved_nodes m WHERE b.virtual_entity_id = m.old_id;
UPDATE public.scope_bindings b SET scope_entity_id = m.new_id FROM pg_temp.moved_nodes m WHERE b.scope_entity_id = m.old_id;

UPDATE public.entity_shares s SET target_entity_type = m.new_type FROM pg_temp.moved_nodes m WHERE s.target_entity_type = m.old_type AND s.target_entity_id = m.entity_id;
UPDATE public.entity_shares s SET recipient_entity_type = m.new_type FROM pg_temp.moved_nodes m WHERE s.recipient_entity_type = m.old_type AND s.recipient_entity_id = m.entity_id;
UPDATE public.roles r SET scope_type = m.new_type FROM pg_temp.moved_nodes m WHERE r.scope_type = m.old_type AND r.scope_id = m.entity_id;
UPDATE public.entity_labels l SET entity_type = m.new_type FROM pg_temp.moved_nodes m WHERE l.entity_type = m.old_type AND l.entity_id = m.entity_id;
UPDATE public.entity_fields f SET entity_type = m.new_type FROM pg_temp.moved_nodes m WHERE f.entity_type = m.old_type AND f.entity_id = m.entity_id::text;

DELETE FROM public.virtual_entities v USING pg_temp.moved_nodes m WHERE v.id = m.old_id;
DROP TABLE pg_temp.moved_nodes;

-- The rows with no node: the permissions and the role presets name the type only.
UPDATE public.permissions SET entity_type = CASE entity_type
    WHEN 'prometheus_query_preset' THEN 'metric_preset' ELSE 'metric_preset_category' END
WHERE entity_type IN ('prometheus_query_preset', 'prometheus_query_preset_category');

UPDATE public.role_permission_presets SET entity_type = CASE entity_type
    WHEN 'prometheus_query_preset' THEN 'metric_preset' ELSE 'metric_preset_category' END
WHERE entity_type IN ('prometheus_query_preset', 'prometheus_query_preset_category');

-- The deployment CPU, memory and GPU utilization averages, the presets the KERNEL auto scaling
-- rules of the deployment migration point to. They belong to the container category when it exists.
INSERT INTO public.metric_presets (id, name, description, rank, category_id, target_type, metric_name, query_template, time_window, filter_labels, group_labels)
SELECT v.id, v.name, v.description, v.rank,
       (SELECT c.id FROM public.metric_preset_categories c WHERE c.id = '9a8382a2-73df-458f-ad40-a0797a9b0909'),
       'session', 'backendai_container_utilization',
       'avg(backendai_container_utilization{${{labels}},container_metric_name="' || v.container_metric_name || '",value_type="pct"})',
       NULL, '{}', '{}'
FROM (VALUES
    ('b50aa296-5077-475d-bedc-9a2933bd8678'::uuid, 'Deployment CPU Utilization (avg)', 'Average CPU utilization (%) of the kernels of a deployment', 300, 'cpu_util'),
    ('4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be'::uuid, 'Deployment Memory Utilization (avg)', 'Average memory utilization (%) of the kernels of a deployment', 310, 'mem'),
    ('a970bd04-2d53-4ba0-8e9f-87ab163a4c94'::uuid, 'Deployment GPU Utilization (avg)', 'Average GPU utilization (%) of the kernels of a deployment', 320, 'cuda_util')
) AS v (id, name, description, rank, container_metric_name)
ON CONFLICT (id) DO NOTHING;

-- Graph rows of the three presets, as the creation of a preset in public writes them: the node, the
-- self own and govern rows, and the public scope that owns and governs the preset.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'metric_preset', id FROM public.metric_presets
WHERE id IN ('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false FROM public.virtual_entities ve
WHERE ve.entity_type = 'metric_preset'
  AND ve.entity_id IN ('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL FROM public.virtual_entities ve
WHERE ve.entity_type = 'metric_preset'
  AND ve.entity_id IN ('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT scope.id, node.id, false
FROM public.virtual_entities node
JOIN public.global_entities pub ON pub.name = 'public'
JOIN public.virtual_entities scope ON scope.entity_type = 'global' AND scope.entity_id = pub.id
WHERE node.entity_type = 'metric_preset'
  AND node.entity_id IN ('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT node.id, scope.id, NULL
FROM public.virtual_entities node
JOIN public.global_entities pub ON pub.name = 'public'
JOIN public.virtual_entities scope ON scope.entity_type = 'global' AND scope.entity_id = pub.id
WHERE node.entity_type = 'metric_preset'
  AND node.entity_id IN ('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')
ON CONFLICT DO NOTHING;

DROP FUNCTION pg_temp.new_label(text, boolean);
DROP FUNCTION pg_temp.fail_on_rows(text, text);
