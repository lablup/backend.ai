-- BEP-1092: an access token is a field of the ingress and is valid on each address of it, and an
-- access login records the ingress next to the frontend of the address the user logged in on.
-- Each row takes the ingress of its frontend. The ids, hashes and expiries stay as they are.
--
-- It stops on a token or a login whose frontend has no row, which only a write around the foreign
-- key leaves, and on tokens of one ingress with the same hash. The messages name row ids only.
--
-- Stop the manager: the old one reads and writes `ingress_frontend_id` of these tables.

-- +goose Up

ALTER TABLE public.ingress_access_tokens ADD COLUMN ingress_id uuid;
ALTER TABLE public.ingress_access_logins ADD COLUMN ingress_id uuid;

UPDATE public.ingress_access_tokens t SET ingress_id = f.ingress_id
FROM public.ingress_frontends f
WHERE f.id = t.ingress_frontend_id;

UPDATE public.ingress_access_logins l SET ingress_id = f.ingress_id
FROM public.ingress_frontends f
WHERE f.id = l.ingress_frontend_id;

-- +goose StatementBegin
DO $$
DECLARE
    broken text;
BEGIN
    SELECT pg_catalog.string_agg(id::text, ', ' ORDER BY id) INTO broken
    FROM public.ingress_access_tokens
    WHERE ingress_id IS NULL;
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'ingress access tokens whose ingress frontend has no row: %', broken;
    END IF;

    SELECT pg_catalog.string_agg(id::text, ', ' ORDER BY id) INTO broken
    FROM public.ingress_access_logins
    WHERE ingress_id IS NULL;
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'ingress access logins whose ingress frontend has no row: %', broken;
    END IF;

    SELECT pg_catalog.string_agg(id::text, ', ' ORDER BY id) INTO broken
    FROM (
        SELECT id, count(*) OVER (PARTITION BY ingress_id, token_hash) AS copies
        FROM public.ingress_access_tokens
    ) t
    WHERE copies > 1;
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'ingress access tokens of one ingress with the same hash: %', broken;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.ingress_frontends
    ADD CONSTRAINT uq_ingress_frontends_id_ingress_id UNIQUE (id, ingress_id);

ALTER TABLE public.ingress_access_tokens
    DROP CONSTRAINT uq_ingress_access_tokens_ingress_frontend_id_token_hash,
    DROP CONSTRAINT fk_ingress_access_tokens_ingress_frontend_id_ingress_frontends,
    DROP COLUMN ingress_frontend_id,
    ALTER COLUMN ingress_id SET NOT NULL,
    ADD CONSTRAINT uq_ingress_access_tokens_ingress_id_token_hash UNIQUE (ingress_id, token_hash),
    ADD CONSTRAINT fk_ingress_access_tokens_ingress_id_ingresses FOREIGN KEY (ingress_id) REFERENCES public.ingresses(id) ON DELETE CASCADE;

-- The frontend of a login is one of its ingress.
ALTER TABLE public.ingress_access_logins
    DROP CONSTRAINT fk_ingress_access_logins_ingress_frontend_id_ingress_frontends,
    ALTER COLUMN ingress_id SET NOT NULL,
    ADD CONSTRAINT fk_ingress_access_logins_ingress_frontend_id_ingress_frontends FOREIGN KEY (ingress_frontend_id, ingress_id) REFERENCES public.ingress_frontends(id, ingress_id) ON DELETE CASCADE;
