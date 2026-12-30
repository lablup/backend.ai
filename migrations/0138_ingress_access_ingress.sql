-- BEP-1092: an access token is a field of the ingress and is valid on each address of it, and an
-- access login records the ingress next to the frontend of the address the user logged in on.
-- Each row takes the ingress of its frontend. The ids, hashes and expiries stay as they are.
--
-- Tokens of one ingress with the same hash are one token: the one that expires last stays, one
-- without an expiry being the last, and a NOTICE counts the others.
--
-- It stops on a token or a login whose frontend has no row, which only a write around the foreign
-- key leaves, and on tokens of one ingress with the same hash that are not of the same user. The
-- messages name row ids only.
--
-- Stop the manager and the worker. The old manager reads and writes `ingress_frontend_id` of these
-- tables. The old worker deletes the ingress of a released last address, and its tokens with it.

-- +goose Up

-- A delete of a frontend locks it before the tokens and logins it cascades to. Lock in that
-- order, at the level ADD CONSTRAINT below takes, so that the two cannot deadlock.
LOCK TABLE public.ingress_frontends IN ACCESS EXCLUSIVE MODE;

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

    SELECT pg_catalog.string_agg(t.id::text, ', ' ORDER BY t.id) INTO broken
    FROM public.ingress_access_tokens t
    WHERE (t.ingress_id, t.token_hash) IN (
        SELECT ingress_id, token_hash
        FROM public.ingress_access_tokens
        GROUP BY ingress_id, token_hash
        HAVING count(DISTINCT COALESCE(user_id::text, '')) > 1
    );
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'ingress access tokens of one ingress with the same hash and different users: %', broken;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    repeated bigint;
BEGIN
    DELETE FROM public.ingress_access_tokens
    WHERE id IN (
        SELECT id
        FROM (
            SELECT id, row_number() OVER (PARTITION BY ingress_id, token_hash ORDER BY expires_at DESC NULLS FIRST, id) AS place
            FROM public.ingress_access_tokens
        ) t
        WHERE place > 1
    );
    GET DIAGNOSTICS repeated = ROW_COUNT;
    IF repeated > 0 THEN
        RAISE NOTICE 'left out % repeated access tokens of one ingress', repeated;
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
