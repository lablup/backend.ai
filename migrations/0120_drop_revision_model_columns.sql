-- BEP-1104: the model columns of deployment_revisions and the table of its preset values are
-- dropped. model_revisions and its tables hold those values.
--
-- It stops on a deployment revision with a model value that its model revision holds otherwise or
-- not at all, or that has no model revision. A mount destination, subpath or permission is a model
-- value when the revision names a model folder or the value is not the default: a model revision
-- made with the model deployment API keeps its mount, and its deployment revision the defaults. A
-- model_definition under a model_definition_override is not such a value: the model revision takes
-- the override only (0111), and the definition is dropped.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    total bigint;
    listed text;
    dropped bigint;
BEGIN
    -- As 0111: a model revision that holds the complete definition of its deployment revision is
    -- resolved. The mark cannot be read from the columns once they are dropped.
    UPDATE public.model_revisions m SET model_definition_resolved = true
    FROM public.deployment_revisions v
    WHERE v.id = m.deployment_revision_id
        AND NOT m.model_definition_resolved
        AND COALESCE(pg_catalog.jsonb_typeof(v.model_definition_override), 'null') = 'null'
        AND pg_catalog.jsonb_typeof(v.model_definition) <> 'null'
        AND m.model_definition_override = v.model_definition;

    SELECT pg_catalog.count(*), pg_catalog.string_agg(x.id::text, ', ' ORDER BY x.id) FILTER (WHERE x.n <= 20)
    INTO total, listed
    FROM (
        SELECT v.id, pg_catalog.row_number() OVER (ORDER BY v.id) AS n
        FROM public.deployment_revisions v
        LEFT JOIN public.model_revisions m ON m.deployment_revision_id = v.id
        WHERE (v.runtime_variant_id IS NOT NULL AND v.runtime_variant_id IS DISTINCT FROM m.runtime_variant_id)
            OR (v.model_vfolder_id IS NOT NULL AND v.model_vfolder_id IS DISTINCT FROM m.model_vfolder_id)
            OR (v.model_definition_path IS NOT NULL AND v.model_definition_path IS DISTINCT FROM m.model_definition_path)
            OR (v.revision_preset_id IS NOT NULL AND v.revision_preset_id IS DISTINCT FROM m.revision_preset_id)
            OR ((v.model_vfolder_id IS NOT NULL OR v.model_mount_destination <> '/models')
                AND v.model_mount_destination IS DISTINCT FROM m.model_mount_destination)
            OR ((v.model_vfolder_id IS NOT NULL OR v.model_mount_subpath IS NOT NULL)
                AND v.model_mount_subpath IS DISTINCT FROM m.model_mount_subpath)
            OR ((v.model_vfolder_id IS NOT NULL OR v.model_mount_permission <> 'ro')
                AND v.model_mount_permission IS DISTINCT FROM m.model_mount_permission)
            OR (COALESCE(pg_catalog.jsonb_typeof(v.model_definition_override) <> 'null', false)
                AND v.model_definition_override IS DISTINCT FROM m.model_definition_override)
            OR (COALESCE(pg_catalog.jsonb_typeof(v.model_definition_override), 'null') = 'null'
                AND COALESCE(pg_catalog.jsonb_typeof(v.model_definition) <> 'null', false)
                AND v.model_definition IS DISTINCT FROM m.model_definition_override)
            OR EXISTS (
                SELECT 1 FROM public.deployment_revision_runtime_variant_preset_values p
                WHERE p.deployment_revision_id = v.id
                    AND NOT EXISTS (
                        SELECT 1 FROM public.model_revision_preset_values q
                        WHERE q.model_revision_id = m.id
                            AND q.runtime_variant_preset_id IS NOT DISTINCT FROM p.runtime_variant_preset_id
                            AND q.preset_target = p.preset_target AND q.value_type = p.value_type
                            AND q.key = p.key AND q.value = p.value))
    ) AS x;
    IF total > 0 THEN
        RAISE EXCEPTION 'deployment revisions with model values that no model revision holds: % rows (at most 20 listed): %', total, listed;
    END IF;

    SELECT pg_catalog.count(*) INTO dropped
    FROM public.deployment_revisions v
    WHERE pg_catalog.jsonb_typeof(v.model_definition_override) <> 'null' AND pg_catalog.jsonb_typeof(v.model_definition) <> 'null';
    RAISE NOTICE 'dropped the model_definition under a model_definition_override of % deployment revisions', dropped;
END
$$;
-- +goose StatementEnd

DROP TABLE public.deployment_revision_runtime_variant_preset_values;

ALTER TABLE public.deployment_revisions
    DROP COLUMN runtime_variant_id,
    DROP COLUMN revision_preset_id,
    DROP COLUMN model_vfolder_id,
    DROP COLUMN model_mount_destination,
    DROP COLUMN model_mount_subpath,
    DROP COLUMN model_mount_permission,
    DROP COLUMN model_definition_path,
    DROP COLUMN model_definition,
    DROP COLUMN model_definition_override;
