-- The categories `container` and `vllm-inference` of a database that came from main have ids the
-- database made (alembic `7af18070fdef`, the fixtures), and `manager seed apply` stops on a category of
-- a seed file name under another id. A category of one of those names takes the id of the seed file,
-- with its values and presets, unless a category already has that id. The three Deployment presets
-- 0047 made without a category then go to `container` when nobody changed them since.

-- +goose Up

CREATE TEMPORARY TABLE pg_temp.moved_categories (old_id uuid NOT NULL, new_id uuid NOT NULL, name text NOT NULL) ON COMMIT DROP;

INSERT INTO pg_temp.moved_categories (old_id, new_id, name)
SELECT c.id, v.id, c.name
FROM (VALUES
    ('9a8382a2-73df-458f-ad40-a0797a9b0909'::uuid, 'container'),
    ('8dd00ede-0381-45f5-87fd-5a28b1c3eb96'::uuid, 'vllm-inference')
) AS v (id, name)
JOIN public.metric_preset_categories c ON c.name = v.name
WHERE NOT EXISTS (SELECT 1 FROM public.metric_preset_categories f WHERE f.id = v.id);

-- The name is unique, so the old row gives it up before the new row takes it.
UPDATE public.metric_preset_categories c SET name = c.id::text
FROM pg_temp.moved_categories m WHERE c.id = m.old_id;

INSERT INTO public.metric_preset_categories (id, name, description, created_at, updated_at)
SELECT m.new_id, m.name, c.description, c.created_at, c.updated_at
FROM pg_temp.moved_categories m JOIN public.metric_preset_categories c ON c.id = m.old_id;

-- `updated_at` of a preset stays, as in 0086.
UPDATE public.metric_presets p SET category_id = m.new_id
FROM pg_temp.moved_categories m WHERE p.category_id = m.old_id;

DELETE FROM public.metric_preset_categories c USING pg_temp.moved_categories m WHERE c.id = m.old_id;

UPDATE public.metric_presets SET category_id = '9a8382a2-73df-458f-ad40-a0797a9b0909'
WHERE id IN ('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')
    AND category_id IS NULL
    AND updated_at = created_at
    AND EXISTS (SELECT 1 FROM public.metric_preset_categories c WHERE c.id = '9a8382a2-73df-458f-ad40-a0797a9b0909');

-- +goose StatementBegin
DO $$
DECLARE
    total bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO total FROM pg_temp.moved_categories;
    IF total > 0 THEN
        RAISE NOTICE '% metric preset categories took the id of the seed files', total;
    END IF;
    SELECT pg_catalog.count(*) INTO total FROM public.metric_preset_categories
    WHERE (name = 'container' AND id <> '9a8382a2-73df-458f-ad40-a0797a9b0909')
        OR (name = 'vllm-inference' AND id <> '8dd00ede-0381-45f5-87fd-5a28b1c3eb96');
    IF total > 0 THEN
        RAISE NOTICE '% metric preset categories keep their id: another category has the id of the seed file', total;
    END IF;
    SELECT pg_catalog.count(*) INTO total FROM public.metric_presets
    WHERE id IN ('b50aa296-5077-475d-bedc-9a2933bd8678', '4c3d4ae5-ba55-4b4b-a2a8-3dd6ddb397be', 'a970bd04-2d53-4ba0-8e9f-87ab163a4c94')
        AND category_id IS NULL
        AND updated_at <> created_at;
    IF total > 0 THEN
        RAISE NOTICE '% Deployment metric presets keep no category: they were changed since they were made', total;
    END IF;
END
$$;
-- +goose StatementEnd
