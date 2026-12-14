-- Needs the session migration that gives idle_checkers the columns settings and metric_preset_id.
-- Runs after the migration `0047_metric_presets.sql`, which renames the labels of the metric presets.

-- +goose Up

-- A preset without a type that an idle checker uses is a session preset: an idle checker can point to
-- a session preset only. One of the type agent is reported.
UPDATE public.metric_presets SET target_type = 'session'
WHERE target_type IS NULL AND id IN (SELECT metric_preset_id FROM public.idle_checkers WHERE metric_preset_id IS NOT NULL);

-- +goose StatementBegin
DO $$
DECLARE
    p record;
BEGIN
    FOR p IN
        SELECT DISTINCT m.id, m.name FROM public.metric_presets m
        JOIN public.idle_checkers c ON c.metric_preset_id = m.id
        WHERE m.target_type = 'agent'
    LOOP
        RAISE NOTICE 'the metric preset % (%) is of the target type agent and an idle checker uses it', p.id, p.name;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- The labels of the settings take the new names, as the labels of the presets did.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.new_label(label text) RETURNS text
    LANGUAGE sql IMMUTABLE
    AS $$
    SELECT CASE label
        WHEN 'session_id' THEN 'backendai_session_id'
        WHEN 'user_id' THEN 'backendai_user_id'
        WHEN 'project_id' THEN 'backendai_project_id'
        WHEN 'kernel_id' THEN 'backendai_kernel_id'
        WHEN 'deployment_id' THEN 'backendai_deployment_id'
        WHEN 'agent_id' THEN 'backendai_agent_id'
        ELSE label
    END
$$;
-- +goose StatementEnd

-- filter_labels is a list of {key, value}: the key takes the new name. The value of the key agent_id is
-- the name of the agent and becomes its id; a checker whose agent does not exist is reported and keeps
-- the value.
-- +goose StatementBegin
DO $$
DECLARE
    c record;
    e record;
BEGIN
    FOR c IN SELECT id, name FROM public.idle_checkers WHERE metric_preset_id IS NOT NULL AND pg_catalog.jsonb_typeof(settings -> 'filter_labels') = 'array' LOOP
        FOR e IN SELECT x.value ->> 'value' AS value FROM public.idle_checkers k, pg_catalog.jsonb_array_elements(k.settings -> 'filter_labels') AS x
                 WHERE k.id = c.id AND x.value ->> 'key' = 'agent_id'
                   AND NOT EXISTS (SELECT 1 FROM public.agents a WHERE a.name = x.value ->> 'value')
        LOOP
            RAISE NOTICE 'the idle checker % filters on the agent %, which does not exist', c.name, e.value;
        END LOOP;
    END LOOP;
END
$$;
-- +goose StatementEnd

UPDATE public.idle_checkers c SET settings = c.settings
    || CASE WHEN pg_catalog.jsonb_typeof(c.settings -> 'filter_labels') = 'array' THEN pg_catalog.jsonb_build_object('filter_labels',
        (SELECT COALESCE(pg_catalog.jsonb_agg(
            CASE WHEN x.value ->> 'key' = 'agent_id' THEN
                pg_catalog.jsonb_build_object('key', 'backendai_agent_id',
                    'value', COALESCE((SELECT pg_catalog.to_jsonb(a.id::text) FROM public.agents a WHERE a.name = x.value ->> 'value'), x.value -> 'value'))
            ELSE x.value || pg_catalog.jsonb_build_object('key', pg_temp.new_label(x.value ->> 'key')) END
            ORDER BY x.n), '[]')
         FROM pg_catalog.jsonb_array_elements(c.settings -> 'filter_labels') WITH ORDINALITY AS x(value, n)))
       ELSE '{}'::jsonb END
    || CASE WHEN pg_catalog.jsonb_typeof(c.settings -> 'group_labels') = 'array' THEN pg_catalog.jsonb_build_object('group_labels',
        (SELECT COALESCE(pg_catalog.jsonb_agg(pg_catalog.to_jsonb(pg_temp.new_label(l)) ORDER BY n), '[]') FROM pg_catalog.jsonb_array_elements_text(c.settings -> 'group_labels') WITH ORDINALITY AS e(l, n)))
       ELSE '{}'::jsonb END
WHERE c.metric_preset_id IS NOT NULL;

DROP FUNCTION pg_temp.new_label(text);
