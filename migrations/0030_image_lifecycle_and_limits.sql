-- The lifecycle of images, the resource limits of an image in a table of their own, the label
-- values an administrator sets next to the scanned labels, and the keys of the aliases.
--
-- `status` DELETED becomes state deleted with the time of the migration as `deleted_at`, and
-- PURGING and PURGE_ERROR become state purging with desired state purged. Any other value is
-- read as ready. The values of `resources` become rows of `image_resource_limits`,
-- a size such as `4g` in bytes. A slot name that `resource_slot_types` lacks gets a disabled slot
-- type, so the value is kept.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT a.id, a.image, length(a.alias) AS n INTO bad
    FROM public.image_aliases a
    WHERE length(a.alias) > 256
    ORDER BY a.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'image_aliases % of the image % has an alias of % characters, over the limit of 256: shorten or remove it and run the migration again',
            bad.id, bad.image, bad.n;
    END IF;

    SELECT i.id, i.name INTO bad
    FROM public.images i
    WHERE jsonb_typeof(i.resources) <> 'object'
    ORDER BY i.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'images.resources of the image % (%) is not a JSON object', bad.name, bad.id;
    END IF;

    SELECT i.id, i.name, e.key INTO bad
    FROM public.images i
    CROSS JOIN LATERAL jsonb_each(i.resources) e(key, value)
    WHERE jsonb_typeof(e.value) <> 'object'
    ORDER BY i.id, e.key
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'images.resources.% of the image % (%) is not a JSON object', bad.key, bad.name, bad.id;
    END IF;

    SELECT i.id, i.name, e.key INTO bad
    FROM public.images i
    CROSS JOIN LATERAL jsonb_each(i.resources) e(key, value)
    WHERE length(e.key) > 64
    ORDER BY i.id, e.key
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'images.resources of the image % (%) has the slot name %, over the limit of 64 characters', bad.name, bad.id, bad.key;
    END IF;
END
$$;
-- +goose StatementEnd

-- The limits as numbers. A value is a number or a size (a number and a unit k, m, g, t, p, e, z or
-- y, with an optional `i`, `b`, `ib`, `byte` or `bytes`), as main reads it. A number may have an
-- exponent (`1e+9`). A maximum of `Infinity` is no maximum.
CREATE TEMPORARY TABLE staged_image_limits ON COMMIT DROP AS
WITH raw AS (
    SELECT i.id AS image_id, i.name AS image_name, e.key AS slot_name,
           NULLIF(e.value ->> 'min', '') AS min_raw,
           CASE WHEN lower(btrim(e.value ->> 'max')) NOT IN ('inf', '+inf', 'infinity', '+infinity')
                THEN NULLIF(e.value ->> 'max', '') END AS max_raw
    FROM public.images i
    CROSS JOIN LATERAL jsonb_each(i.resources) e(key, value)
), tokens AS (
    SELECT raw.*,
           regexp_match(lower(regexp_replace(raw.min_raw, '[_\s]', '', 'g')), '^([0-9]+(?:\.[0-9]+)?(?:e[+-]?[0-9]+)?)([kmgtpezy]?)(?:i?b(?:ytes?)?)?$') AS min_tok,
           regexp_match(lower(regexp_replace(raw.max_raw, '[_\s]', '', 'g')), '^([0-9]+(?:\.[0-9]+)?(?:e[+-]?[0-9]+)?)([kmgtpezy]?)(?:i?b(?:ytes?)?)?$') AS max_tok
    FROM raw
)
SELECT t.image_id, t.image_name, t.slot_name, t.min_raw, t.max_raw,
       CASE WHEN t.min_tok IS NOT NULL
            THEN t.min_tok[1]::numeric * power(2::numeric, 10 * CASE WHEN t.min_tok[2] = '' THEN 0 ELSE position(t.min_tok[2] IN 'kmgtpezy') END) END AS min_value,
       CASE WHEN t.max_tok IS NOT NULL
            THEN t.max_tok[1]::numeric * power(2::numeric, 10 * CASE WHEN t.max_tok[2] = '' THEN 0 ELSE position(t.max_tok[2] IN 'kmgtpezy') END) END AS max_value
FROM tokens t
WHERE t.min_raw IS NOT NULL OR t.max_raw IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT s.image_id, s.image_name, s.slot_name, s.min_raw, s.max_raw INTO bad
    FROM staged_image_limits s
    WHERE (s.min_raw IS NOT NULL AND s.min_value IS NULL)
       OR (s.max_raw IS NOT NULL AND s.max_value IS NULL)
       OR s.min_value >= 1e18 OR s.max_value >= 1e18
    ORDER BY s.image_id, s.slot_name
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'images.resources.% of the image % (%) has a value that is not a number or does not fit: min %, max %',
            bad.slot_name, bad.image_name, bad.image_id, bad.min_raw, bad.max_raw;
    END IF;

    FOR bad IN
        SELECT s.image_id, s.image_name, s.slot_name, s.min_raw, s.max_raw
        FROM staged_image_limits s
        WHERE s.min_value <> round(s.min_value, 6) OR s.max_value <> round(s.max_value, 6)
        ORDER BY s.image_id, s.slot_name
    LOOP
        RAISE NOTICE 'images.resources.% of the image % (%) has a value with more than 6 decimals, which is rounded to 6: min %, max %',
            bad.slot_name, bad.image_name, bad.image_id, bad.min_raw, bad.max_raw;
    END LOOP;

    SELECT s.image_id, s.image_name, s.slot_name, s.min_raw, s.max_raw INTO bad
    FROM staged_image_limits s
    WHERE s.min_value > s.max_value
    ORDER BY s.image_id, s.slot_name
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'images.resources.% of the image % (%) has a min above its max: min %, max %',
            bad.slot_name, bad.image_name, bad.image_id, bad.min_raw, bad.max_raw;
    END IF;
END
$$;
-- +goose StatementEnd

-- A slot name no slot type has is added as a disabled count type, with the node and the edges a
-- slot type created in the public scope has: the node, the self own and govern rows, and the
-- global and public scopes owning and governing it.
CREATE TEMPORARY TABLE new_slot_types ON COMMIT DROP AS
WITH ins AS (
    INSERT INTO public.resource_slot_types (slot_name, slot_type, enabled)
    SELECT DISTINCT s.slot_name, 'count', false
    FROM staged_image_limits s
    WHERE NOT EXISTS (SELECT 1 FROM public.resource_slot_types t WHERE t.slot_name = s.slot_name)
    RETURNING id, slot_name
)
SELECT id, slot_name FROM ins;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'resource_slot_type', id FROM new_slot_types
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
JOIN new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
JOIN new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
JOIN new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name IN ('global', 'public')
) g
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
JOIN new_slot_types n ON ve.entity_type = 'resource_slot_type' AND ve.entity_id = n.id
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name IN ('global', 'public')
) g
ON CONFLICT DO NOTHING;

CREATE TABLE public.image_resource_limits (
    image_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    min numeric(24,6),
    max numeric(24,6),
    CONSTRAINT pk_image_resource_limits PRIMARY KEY (image_id, resource_slot_type_id),
    CONSTRAINT fk_image_resource_limits_image_id FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE CASCADE,
    CONSTRAINT fk_image_resource_limits_resource_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT,
    CONSTRAINT ck_image_resource_limits_a_bound CHECK (min IS NOT NULL OR max IS NOT NULL),
    CONSTRAINT ck_image_resource_limits_range CHECK (min <= max)
);

CREATE INDEX ix_image_resource_limits_resource_slot_type_id ON public.image_resource_limits USING btree (resource_slot_type_id);

INSERT INTO public.image_resource_limits (image_id, resource_slot_type_id, min, max)
SELECT s.image_id, t.id, s.min_value, s.max_value
FROM staged_image_limits s
JOIN public.resource_slot_types t ON t.slot_name = s.slot_name;

-- The lifecycle and the label values of the administrator.
ALTER TABLE public.images
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN deleted_at timestamp with time zone,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD COLUMN label_overrides jsonb DEFAULT '{}' NOT NULL;

UPDATE public.images SET state = 'deleted', deleted_at = now() WHERE status = 'DELETED';
UPDATE public.images SET state = 'purging', desired_state = 'purged', deleted_at = now() WHERE status IN ('PURGING', 'PURGE_ERROR');

ALTER TABLE public.images
    DROP COLUMN status,
    DROP COLUMN resources,
    ADD CONSTRAINT ck_images_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_images_state CHECK (state IN ('ready', 'deleted', 'purging')),
    ADD CONSTRAINT ck_images_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_images_purge_request CHECK (desired_state IS NULL OR state IN ('deleted', 'purging')),
    ADD CONSTRAINT ck_images_label_overrides_object CHECK (jsonb_typeof(label_overrides) = 'object');

-- The order of the search: created_at, with the id as the last key.
DROP INDEX public.ix_images_created_at;
CREATE INDEX ix_images_created_at ON public.images USING btree (created_at, id);
CREATE INDEX ix_images_updated_at ON public.images USING btree (updated_at, id);
CREATE INDEX ix_images_last_used_at ON public.images USING btree (last_used_at, id);
CREATE INDEX ix_images_desired_state ON public.images USING btree (id) WHERE desired_state IS NOT NULL;

-- An alias row without an alias is no alias.
DELETE FROM public.image_aliases WHERE alias IS NULL;
ALTER TABLE public.image_aliases
    ALTER COLUMN alias SET NOT NULL,
    ALTER COLUMN alias TYPE character varying(256);
ALTER TABLE public.image_aliases RENAME COLUMN image TO image_id;
ALTER TABLE public.image_aliases RENAME CONSTRAINT fk_image_aliases_image_images TO fk_image_aliases_image_id_images;
CREATE INDEX ix_image_aliases_image_id ON public.image_aliases USING btree (image_id);
