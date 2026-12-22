-- BEP-1097, BEP-1102: a metric preset and its category are catalog rows with no permission, and
-- a query template is the PromQL that runs.
--   * ${{labels}} goes with the comma next to it.
--   * ${{window}} becomes the time window of the preset, 5m when it has none, and the window is
--     stored.
--   * `by (${{group_by}})` goes as a whole; elsewhere the variable goes with the comma next to
--     it. The label names stay in group_labels.
--   * The permission, label, field and graph rows of the two types are deleted.
-- `updated_at` of a preset stays: `manager seed apply` fills the category of a preset 0047 made
-- only while the row has not changed.

-- +goose Up

-- +goose StatementBegin
CREATE FUNCTION pg_temp.plain_promql(template text, window_text text) RETURNS text
    LANGUAGE plpgsql IMMUTABLE
    AS $$
DECLARE
    q text := template;
BEGIN
    IF q !~ '\$\{\{' THEN
        RETURN q;
    END IF;
    -- `name{${{labels}}}` becomes `name`
    q := pg_catalog.regexp_replace(q, '([a-zA-Z0-9_:])\{\s*\$\{\{\s*labels\s*\}\}\s*\}', '\1', 'g');
    q := pg_catalog.regexp_replace(q, '\$\{\{\s*labels\s*\}\}\s*,\s*', '', 'g');
    q := pg_catalog.regexp_replace(q, '\s*,\s*\$\{\{\s*labels\s*\}\}', '', 'g');
    q := pg_catalog.regexp_replace(q, '\$\{\{\s*labels\s*\}\}', '', 'g');
    q := pg_catalog.regexp_replace(q, '\$\{\{\s*window\s*\}\}', pg_catalog.replace(window_text, '\', '\\'), 'g');
    q := pg_catalog.regexp_replace(q, '\s*\mby\s*\(\s*\$\{\{\s*group_by\s*\}\}\s*\)', '', 'gi');
    q := pg_catalog.regexp_replace(q, '\s*,\s*\$\{\{\s*group_by\s*\}\}', '', 'g');
    q := pg_catalog.regexp_replace(q, '\$\{\{\s*group_by\s*\}\}\s*,\s*', '', 'g');
    RETURN pg_catalog.regexp_replace(q, '\$\{\{\s*group_by\s*\}\}', '', 'g');
END
$$;
-- +goose StatementEnd

-- A template the statement above may not turn into PromQL is named: a variable in a place it is
-- not expected, a variable left over, and a window that is not a duration. So is a selector with
-- `${{labels}}` and no metric name that keeps no condition of a non-empty value: PromQL refuses it. The preset keeps the converted text; an update fixes it.
-- +goose StatementBegin
DO $$
DECLARE
    p record;
BEGIN
    FOR p IN
        SELECT m.id, m.name
        FROM public.metric_presets m
        WHERE m.query_template ~ '\$\{\{'
            AND (
                pg_catalog.regexp_replace(m.query_template, '([{,])\s*\$\{\{\s*labels\s*\}\}(?=\s*[,}])', '\1', 'g') ~ '\$\{\{\s*labels\s*\}\}'
                OR pg_catalog.regexp_replace(m.query_template, '([(,])\s*\$\{\{\s*group_by\s*\}\}(?=\s*[,)])', '\1', 'g') ~ '\$\{\{\s*group_by\s*\}\}'
                OR pg_temp.plain_promql(m.query_template, COALESCE(NULLIF(m.time_window, ''), '5m')) ~ '\$\{\{'
                -- s.g is a selector with the labels: its metric name and the text in the braces
                OR EXISTS (
                    SELECT 1 FROM pg_catalog.regexp_matches(
                        pg_catalog.regexp_replace(m.query_template, '\$\{\{\s*labels\s*\}\}', '@@labels@@', 'g'),
                        '(?:([a-zA-Z_:][a-zA-Z0-9_:]*)\s*)?\{([^{}]*@@labels@@[^{}]*)\}', 'g') AS s(g)
                    WHERE (s.g[1] IS NULL
                            OR pg_catalog.lower(s.g[1]) IN ('and', 'or', 'unless', 'bool', 'atan2', 'group_left', 'group_right'))
                        AND s.g[2] !~ '(^|,)\s*[a-zA-Z_][a-zA-Z0-9_]*\s*(=\s*"[^"]|=~\s*"[^"*?|]+")'
                )
                OR (m.query_template ~ '\$\{\{\s*window\s*\}\}' AND COALESCE(NULLIF(m.time_window, ''), '5m') !~ '^([0-9]+(ms|s|m|h|d|w|y))+$')
            )
        ORDER BY m.id
    LOOP
        RAISE NOTICE 'the query template of the metric preset % (%) may not be PromQL after its variables were removed: check it and update it', p.id, p.name;
    END LOOP;
END
$$;
-- +goose StatementEnd

UPDATE public.metric_presets SET
    time_window = CASE WHEN query_template ~ '\$\{\{\s*window\s*\}\}' THEN COALESCE(NULLIF(time_window, ''), '5m') ELSE time_window END,
    query_template = pg_temp.plain_promql(query_template, COALESCE(NULLIF(time_window, ''), '5m'))
WHERE query_template ~ '\$\{\{';

DROP FUNCTION pg_temp.plain_promql(text, text);

-- A role and a preset that lose a row get a new `updated_at`, as every change of the permission
-- list does.
WITH removed AS (
    DELETE FROM public.permissions WHERE entity_type IN ('metric_preset', 'metric_preset_category') RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM removed);

WITH removed AS (
    DELETE FROM public.role_permission_presets WHERE entity_type IN ('metric_preset', 'metric_preset_category') RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM removed);

DELETE FROM public.entity_labels WHERE entity_type IN ('metric_preset', 'metric_preset_category');
DELETE FROM public.entity_fields WHERE entity_type IN ('metric_preset', 'metric_preset_category');

-- The memberships, bindings, shares and roles of a node go with it.
DELETE FROM public.virtual_entities WHERE entity_type IN ('metric_preset', 'metric_preset_category');
