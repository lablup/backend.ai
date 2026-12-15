-- The runtime variant presets refer to their runtime variant by a foreign key and take the
-- constraints and indexes of the v2 schema.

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

SELECT pg_temp.fail_on_rows('runtime variant presets with a preset_target other than env and args', $q$
    SELECT id, name FROM public.runtime_variant_presets WHERE preset_target NOT IN ('env', 'args')
$q$);

SELECT pg_temp.fail_on_rows('runtime variant presets with a value_type other than str, int, float, bool and flag', $q$
    SELECT id, name FROM public.runtime_variant_presets WHERE value_type NOT IN ('str', 'int', 'float', 'bool', 'flag')
$q$);

SELECT pg_temp.fail_on_rows('runtime variant presets of the value_type flag that are not of the preset_target args', $q$
    SELECT id, name FROM public.runtime_variant_presets WHERE value_type = 'flag' AND preset_target <> 'args'
$q$);

-- The nodes of the rows that go, and what goes with them: the roles scoped to them, the shares naming
-- them and the labels (what the graph Teardown removes).
CREATE TEMPORARY TABLE pg_temp.gone_keys (entity_type text NOT NULL, entity_id uuid NOT NULL);

WITH RECURSIVE keys (entity_type, entity_id) AS (
    SELECT 'runtime_variant_preset', p.id FROM public.runtime_variant_presets p WHERE NOT EXISTS (SELECT 1 FROM public.runtime_variants v WHERE v.id = p.runtime_variant)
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

-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM public.runtime_variant_presets p
    WHERE NOT EXISTS (SELECT 1 FROM public.runtime_variants v WHERE v.id = p.runtime_variant);
    GET DIAGNOSTICS removed = ROW_COUNT;
    RAISE NOTICE 'deleted % runtime variant presets of a runtime variant that does not exist', removed;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.runtime_variant_presets RENAME COLUMN runtime_variant TO runtime_variant_id;
ALTER TABLE public.runtime_variant_presets ADD CONSTRAINT fk_runtime_variant_presets_runtime_variant_id_runtime_variants
    FOREIGN KEY (runtime_variant_id) REFERENCES public.runtime_variants(id) ON DELETE CASCADE;
ALTER TABLE public.runtime_variant_presets ADD CONSTRAINT ck_runtime_variant_presets_preset_target CHECK (preset_target IN ('env', 'args'));
ALTER TABLE public.runtime_variant_presets ADD CONSTRAINT ck_runtime_variant_presets_value_type CHECK (value_type IN ('str', 'int', 'float', 'bool', 'flag'));
ALTER TABLE public.runtime_variant_presets ADD CONSTRAINT ck_runtime_variant_presets_flag_args CHECK (value_type <> 'flag' OR preset_target = 'args');

CREATE INDEX ix_runtime_variant_presets_rank ON public.runtime_variant_presets USING btree (rank, id);
CREATE INDEX ix_runtime_variant_presets_name ON public.runtime_variant_presets USING btree (name, id);
CREATE INDEX ix_runtime_variant_presets_added_version ON public.runtime_variant_presets USING btree (added_version_major, added_version_minor, added_version_patch);
CREATE INDEX ix_runtime_variant_presets_deprecated_version ON public.runtime_variant_presets USING btree (deprecated_version_major, deprecated_version_minor, deprecated_version_patch);
CREATE INDEX ix_runtime_variant_presets_created_at ON public.runtime_variant_presets USING btree (created_at, id);
CREATE INDEX ix_runtime_variant_presets_updated_at ON public.runtime_variant_presets USING btree (updated_at, id);
CREATE INDEX ix_runtime_variants_created_at ON public.runtime_variants USING btree (created_at, id);
CREATE INDEX ix_runtime_variants_updated_at ON public.runtime_variants USING btree (updated_at, id);

DROP FUNCTION pg_temp.fail_on_rows(text, text);
