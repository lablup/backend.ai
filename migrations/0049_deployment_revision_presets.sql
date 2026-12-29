-- The deployment revision presets: foreign keys to the runtime variant and the image, the
-- strategy and its settings under their v2 names, the resource slots by slot type id, and the
-- runtime variant preset values as rows of their own.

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

-- The nodes of the rows that go, and what goes with them: the roles scoped to them, the shares naming
-- them and the labels (what the graph Teardown removes).
CREATE TEMPORARY TABLE pg_temp.gone_keys (entity_type text NOT NULL, entity_id uuid NOT NULL);

WITH RECURSIVE keys (entity_type, entity_id) AS (
    SELECT 'deployment_preset', p.id FROM public.deployment_revision_presets p WHERE NOT EXISTS (SELECT 1 FROM public.runtime_variants v WHERE v.id = p.runtime_variant)
        OR NOT EXISTS (SELECT 1 FROM public.images i WHERE i.id = p.image_id)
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

-- A preset of a runtime variant or an image that does not exist cannot be used. main lets a request
-- name another image, but a preset here has one. The revisions made from it name no preset.
-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM public.deployment_revision_presets p
    WHERE NOT EXISTS (SELECT 1 FROM public.runtime_variants v WHERE v.id = p.runtime_variant);
    GET DIAGNOSTICS removed = ROW_COUNT;
    RAISE NOTICE 'deleted % deployment revision presets of a runtime variant that does not exist', removed;
    DELETE FROM public.deployment_revision_presets p
    WHERE NOT EXISTS (SELECT 1 FROM public.images i WHERE i.id = p.image_id);
    GET DIAGNOSTICS removed = ROW_COUNT;
    RAISE NOTICE 'deleted % deployment revision presets of an image that does not exist', removed;
END
$$;
-- +goose StatementEnd

SELECT pg_temp.fail_on_rows('deployment revision presets whose cluster_mode is not single-node or multi-node', $q$
    SELECT id, name FROM public.deployment_revision_presets
    WHERE pg_catalog.replace(pg_catalog.lower(cluster_mode), '_', '-') NOT IN ('single-node', 'multi-node')
$q$);

SELECT pg_temp.fail_on_rows('deployment revision presets whose resource_opts are not a list of {name, value}', $q$
    SELECT id, name FROM public.deployment_revision_presets
    WHERE (pg_catalog.jsonb_typeof(resource_opts) = 'array'
        AND NOT pg_catalog.jsonb_path_exists(resource_opts, '$[*] ? (@.type() != "object" || !(exists(@.name)) || !(exists(@.value)))')) IS NOT TRUE
$q$);

SELECT pg_temp.fail_on_rows('deployment revision presets whose preset_values are not a list', $q$
    SELECT id, name FROM public.deployment_revision_presets WHERE pg_catalog.jsonb_typeof(preset_values) IS DISTINCT FROM 'array'
$q$);

SELECT pg_temp.fail_on_rows('deployment revision presets with a cluster_size under 1 or a replica_count under 0', $q$
    SELECT id, name FROM public.deployment_revision_presets
    WHERE cluster_size < 1 OR replica_count < 0
$q$);

SELECT pg_temp.fail_on_rows('deployment revision presets whose deployment_strategy_spec is not an object of at most 8192 bytes', $q$
    SELECT id, name FROM public.deployment_revision_presets
    WHERE (pg_catalog.jsonb_typeof(deployment_strategy_spec) = 'object' AND pg_catalog.octet_length(deployment_strategy_spec::text) <= 8192) IS NOT TRUE
$q$);

SELECT pg_temp.fail_on_rows('preset resource slots with a negative quantity', $q$
    SELECT s.id, p.name FROM public.preset_resource_slots s JOIN public.deployment_revision_presets p ON p.id = s.preset_id WHERE s.quantity < 0
$q$);

-- main accepts a quantity of 0; a preset here holds the slots it asks for.
-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM public.preset_resource_slots WHERE quantity = 0;
    GET DIAGNOSTICS removed = ROW_COUNT;
    RAISE NOTICE 'deleted % preset resource slots with a quantity of 0', removed;
END
$$;
-- +goose StatementEnd

-- main does not clean up the revisions of a deployment with a limit of 0 or less: the limit means no
-- limit, which is the largest value now.
-- +goose StatementBegin
DO $$
DECLARE
    changed bigint;
    repeated bigint;
BEGIN
    -- main takes the last resource option of a name, and so does the UPDATE below.
    SELECT pg_catalog.count(*) INTO repeated FROM public.deployment_revision_presets p
    WHERE pg_catalog.jsonb_array_length(p.resource_opts)
        <> (SELECT pg_catalog.count(DISTINCT o.entry ->> 'name') FROM pg_catalog.jsonb_array_elements(p.resource_opts) AS o(entry));
    RAISE NOTICE '% deployment revision presets repeated a resource option name, the last value stays', repeated;
    UPDATE public.deployment_revision_presets SET revision_history_limit = 2147483647 WHERE revision_history_limit <= 0;
    GET DIAGNOSTICS changed = ROW_COUNT;
    RAISE NOTICE '% deployment revision presets had a revision_history_limit of 0 or less, now 2147483647', changed;
END
$$;
-- +goose StatementEnd

-- The runtime variant preset values leave the jsonb column. An entry whose preset does not exist
-- is not moved; of two entries of one preset the later one stays.
CREATE TABLE public.deployment_revision_preset_values (
    deployment_revision_preset_id uuid NOT NULL,
    runtime_variant_preset_id uuid NOT NULL,
    value text NOT NULL,
    CONSTRAINT pk_deployment_revision_preset_values PRIMARY KEY (deployment_revision_preset_id, runtime_variant_preset_id),
    CONSTRAINT fk_deployment_revision_preset_values_preset_id FOREIGN KEY (deployment_revision_preset_id)
        REFERENCES public.deployment_revision_presets(id) ON DELETE CASCADE,
    CONSTRAINT fk_deployment_revision_preset_values_variant_preset_id FOREIGN KEY (runtime_variant_preset_id)
        REFERENCES public.runtime_variant_presets(id) ON DELETE CASCADE
);

CREATE INDEX ix_deployment_revision_preset_values_variant_preset_id ON public.deployment_revision_preset_values USING btree (runtime_variant_preset_id);

-- +goose StatementBegin
DO $$
DECLARE
    entries bigint;
    moved bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO entries
    FROM public.deployment_revision_presets p, pg_catalog.jsonb_array_elements(p.preset_values) AS e;

    INSERT INTO public.deployment_revision_preset_values (deployment_revision_preset_id, runtime_variant_preset_id, value)
    SELECT DISTINCT ON (e.preset_id, e.variant_preset_id) e.preset_id, e.variant_preset_id, e.value
    FROM (
        SELECT p.id AS preset_id, rvp.id AS variant_preset_id, v.entry ->> 'value' AS value, v.n
        FROM public.deployment_revision_presets p
        CROSS JOIN LATERAL pg_catalog.jsonb_array_elements(p.preset_values) WITH ORDINALITY AS v(entry, n)
        JOIN public.runtime_variant_presets rvp
          ON v.entry ->> 'preset_id' ~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$'
         AND rvp.id = (v.entry ->> 'preset_id')::uuid
        WHERE v.entry ->> 'value' IS NOT NULL
    ) e
    ORDER BY e.preset_id, e.variant_preset_id, e.n DESC;
    GET DIAGNOSTICS moved = ROW_COUNT;
    RAISE NOTICE 'moved % of % deployment revision preset values, the others have no runtime variant preset or repeat one', moved, entries;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.deployment_revision_presets DROP COLUMN preset_values;

-- The resource slots refer to the slot type by its id.
ALTER TABLE public.preset_resource_slots RENAME TO deployment_revision_preset_resource_slots;
ALTER TABLE public.deployment_revision_preset_resource_slots RENAME COLUMN preset_id TO deployment_revision_preset_id;
ALTER TABLE public.deployment_revision_preset_resource_slots RENAME CONSTRAINT fk_preset_resource_slots_preset_id_drp TO fk_deployment_revision_preset_resource_slots_preset_id;
ALTER TABLE public.deployment_revision_preset_resource_slots ADD COLUMN resource_slot_type_id uuid;

UPDATE public.deployment_revision_preset_resource_slots s
SET resource_slot_type_id = t.id
FROM public.resource_slot_types t
WHERE t.slot_name = s.slot_name;

ALTER TABLE public.deployment_revision_preset_resource_slots ALTER COLUMN resource_slot_type_id SET NOT NULL;
ALTER TABLE public.deployment_revision_preset_resource_slots DROP CONSTRAINT pk_preset_resource_slots;
ALTER TABLE public.deployment_revision_preset_resource_slots DROP CONSTRAINT uq_preset_resource_slots_id;
ALTER TABLE public.deployment_revision_preset_resource_slots DROP CONSTRAINT fk_preset_resource_slots_slot_name_resource_slot_types;
ALTER TABLE public.deployment_revision_preset_resource_slots DROP COLUMN slot_name;
ALTER TABLE public.deployment_revision_preset_resource_slots DROP COLUMN id;
ALTER TABLE public.deployment_revision_preset_resource_slots ADD CONSTRAINT pk_deployment_revision_preset_resource_slots PRIMARY KEY (deployment_revision_preset_id, resource_slot_type_id);
ALTER TABLE public.deployment_revision_preset_resource_slots ADD CONSTRAINT fk_deployment_revision_preset_resource_slots_slot_type_id
    FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT;
ALTER TABLE public.deployment_revision_preset_resource_slots ADD CONSTRAINT ck_deployment_revision_preset_resource_slots_quantity CHECK (quantity > 0);
CREATE INDEX ix_deployment_revision_preset_resource_slots_slot_type_id ON public.deployment_revision_preset_resource_slots USING btree (resource_slot_type_id);

-- The preset table.
ALTER TABLE public.deployment_revision_presets RENAME COLUMN runtime_variant TO runtime_variant_id;
ALTER TABLE public.deployment_revision_presets RENAME COLUMN deployment_strategy TO strategy;
ALTER TABLE public.deployment_revision_presets RENAME COLUMN deployment_strategy_spec TO strategy_settings;

-- main stores a rolling amount with both count and percent, one of them null; v2 takes one key.
UPDATE public.deployment_revision_presets SET
    strategy = pg_catalog.lower(strategy),
    strategy_settings = pg_catalog.jsonb_strip_nulls(strategy_settings),
    cluster_mode = pg_catalog.replace(pg_catalog.lower(cluster_mode), '_', '-'),
    resource_opts = COALESCE((
        SELECT pg_catalog.jsonb_object_agg(o.entry ->> 'name', o.entry ->> 'value' ORDER BY o.n)
        FROM pg_catalog.jsonb_array_elements(resource_opts) WITH ORDINALITY AS o(entry, n)
    ), '{}');

ALTER TABLE public.deployment_revision_presets ALTER COLUMN strategy SET DEFAULT 'rolling';
ALTER TABLE public.deployment_revision_presets ALTER COLUMN resource_opts SET DEFAULT '{}';

ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT fk_deployment_revision_presets_runtime_variant_id_variants
    FOREIGN KEY (runtime_variant_id) REFERENCES public.runtime_variants(id) ON DELETE CASCADE;
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT fk_deployment_revision_presets_image_id_images
    FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE RESTRICT;
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT ck_deployment_revision_presets_cluster_size CHECK (cluster_size >= 1);
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT ck_deployment_revision_presets_replica_count CHECK (replica_count >= 0);
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT ck_deployment_revision_presets_revision_history_limit CHECK (revision_history_limit > 0);
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT ck_deployment_revision_presets_cluster_mode CHECK (cluster_mode IN ('single-node', 'multi-node'));
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT ck_deployment_revision_presets_strategy_settings_object CHECK (pg_catalog.jsonb_typeof(strategy_settings) = 'object');
ALTER TABLE public.deployment_revision_presets ADD CONSTRAINT ck_deployment_revision_presets_strategy_settings_size CHECK (pg_catalog.octet_length(strategy_settings::text) <= 8192);

CREATE INDEX ix_deployment_revision_presets_image_id ON public.deployment_revision_presets USING btree (image_id);
CREATE INDEX ix_deployment_revision_presets_name ON public.deployment_revision_presets USING btree (name, id);
CREATE INDEX ix_deployment_revision_presets_rank ON public.deployment_revision_presets USING btree (rank, id);
CREATE INDEX ix_deployment_revision_presets_created_at ON public.deployment_revision_presets USING btree (created_at, id);
CREATE INDEX ix_deployment_revision_presets_updated_at ON public.deployment_revision_presets USING btree (updated_at, id);
CREATE INDEX ix_deployment_revision_presets_strategy_settings ON public.deployment_revision_presets USING gin (strategy_settings jsonb_path_ops);

DROP FUNCTION pg_temp.fail_on_rows(text, text);
