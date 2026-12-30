-- BEP-1092: the access tokens of deployments become access tokens of ingresses, and a token
-- without an expiry is one a dependency of a deployment group refers to.
--
-- A token of `deployment_access_tokens` takes the ingress of the frontend the `url` of its
-- deployment is of (ingressfrontend.PublicFrontendOf), with its id, hash, expiry and creation
-- time. One without an expiry that no dependency refers to gets the longest lifetime of an access
-- token, 365 days. Expired ones and those of a deployment with no frontend that is not releasing
-- are left out and counted, and a dependency that referred to one loses its token. The rows of
-- `deployment_access_tokens` stay.
--
-- It stops when an ingress access token has the id of a token to move, or its hash on the same
-- ingress. The message names token ids only.
--
-- Stop the manager and the worker: the old ones read and write the columns and rows this file
-- changes.

-- +goose Up

-- The tokens of the dependencies have no expiry and no group.
ALTER TABLE public.ingress_access_tokens DROP CONSTRAINT ck_ingress_access_tokens_expires_at;

CREATE TEMPORARY TABLE pg_temp.deployment_tokens ON COMMIT DROP AS
WITH frontends AS (
    -- The order of ingressfrontend.PublicFrontendOf.
    SELECT DISTINCT ON (b.entity_id) b.entity_id AS deployment_id, f.ingress_id
    FROM public.ingress_backends b
    JOIN public.ingress_frontends f ON f.ingress_id = b.ingress_id
    JOIN public.ingress_gateway_groups g ON g.id = f.ingress_gateway_group_id
    JOIN public.deployments d ON d.id = b.entity_id
    LEFT JOIN public.replica_groups r ON r.id = d.primary_replica_group_id
    LEFT JOIN public.deployment_revision_ports p
        ON p.deployment_revision_id = COALESCE(r.current_revision_id, d.target_revision_id) AND p.port = b.port
    WHERE b.entity_type = 'deployment' AND f.state <> 'releasing'
    ORDER BY b.entity_id,
        CASE WHEN b.port IS NULL THEN 0 WHEN p.position IS NOT NULL THEN 1 ELSE 2 END,
        COALESCE(p.position, 0), COALESCE(b.port, 0),
        f.url IS NULL, g.purpose = 'public', NOT g.is_default, f.id
)
SELECT t.id, f.ingress_id, t.token_hash, t.created_at,
    -- 8760 hours is 365 days.
    CASE WHEN t.expires_at IS NULL AND NOT EXISTS (
        SELECT 1 FROM public.deployment_group_dependencies e WHERE e.access_token_id = t.id
    ) THEN now() + interval '8760 hours' ELSE t.expires_at END AS expires_at,
    t.expires_at IS NULL AND NOT EXISTS (
        SELECT 1 FROM public.deployment_group_dependencies e WHERE e.access_token_id = t.id
    ) AS limited
FROM public.deployment_access_tokens t
LEFT JOIN frontends f ON f.deployment_id = t.deployment_id;

-- +goose StatementBegin
DO $$
DECLARE
    broken text;
    moved bigint;
    limited bigint;
    expired bigint;
    no_frontend bigint;
BEGIN
    SELECT pg_catalog.string_agg(t.id::text, ', ' ORDER BY t.id) INTO broken
    FROM pg_temp.deployment_tokens AS t
    WHERE t.ingress_id IS NOT NULL AND (t.expires_at IS NULL OR t.expires_at > now())
        AND EXISTS (
            SELECT 1 FROM public.ingress_access_tokens AS a
            WHERE a.id = t.id OR (a.ingress_id = t.ingress_id AND a.token_hash = t.token_hash));
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'deployment access tokens whose id or hash an ingress access token has: %', broken;
    END IF;

    INSERT INTO public.ingress_access_tokens (id, ingress_id, token_hash, expires_at, created_at)
    SELECT t.id, t.ingress_id, t.token_hash, t.expires_at, t.created_at
    FROM pg_temp.deployment_tokens AS t
    WHERE t.ingress_id IS NOT NULL AND (t.expires_at IS NULL OR t.expires_at > now());
    GET DIAGNOSTICS moved = ROW_COUNT;

    SELECT pg_catalog.count(*) FILTER (WHERE t.expires_at <= now()),
        pg_catalog.count(*) FILTER (WHERE t.ingress_id IS NULL AND (t.expires_at IS NULL OR t.expires_at > now())),
        pg_catalog.count(*) FILTER (WHERE t.limited AND t.ingress_id IS NOT NULL)
    INTO expired, no_frontend, limited
    FROM pg_temp.deployment_tokens AS t;
    RAISE NOTICE 'moved % access tokens of deployments to ingresses, % of them given an expiry of 365 days', moved, limited;
    RAISE NOTICE 'left out % expired access tokens of deployments', expired;
    RAISE NOTICE 'left out % access tokens of deployments without an ingress frontend', no_frontend;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    cleared bigint;
BEGIN
    UPDATE public.deployment_group_dependencies AS e
    SET access_token_id = NULL, token = NULL
    WHERE e.access_token_id IS NOT NULL
        AND NOT EXISTS (SELECT 1 FROM public.ingress_access_tokens AS a WHERE a.id = e.access_token_id);
    GET DIAGNOSTICS cleared = ROW_COUNT;
    RAISE NOTICE 'removed the access token of % dependencies of deployment groups', cleared;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.deployment_group_dependencies
    DROP CONSTRAINT fk_deployment_group_dependencies_access_token_id,
    ADD CONSTRAINT fk_deployment_group_dependencies_access_token_id FOREIGN KEY (access_token_id)
        REFERENCES public.ingress_access_tokens(id) ON DELETE SET NULL;

-- A token of an ingress without an expiry that no dependency refers to.
-- +goose StatementBegin
DO $$
DECLARE
    limited bigint;
BEGIN
    UPDATE public.ingress_access_tokens AS a
    SET expires_at = now() + interval '8760 hours'
    WHERE a.expires_at IS NULL
        AND NOT EXISTS (SELECT 1 FROM public.deployment_group_dependencies AS e WHERE e.access_token_id = a.id);
    GET DIAGNOSTICS limited = ROW_COUNT;
    IF limited > 0 THEN
        RAISE NOTICE 'gave % ingress access tokens without an expiry one of 365 days', limited;
    END IF;
END
$$;
-- +goose StatementEnd

-- `unexpiring_id` is the id of a token without an expiry, and its foreign key, checked at the
-- commit, refuses such a token no dependency refers to.
ALTER TABLE public.ingress_access_tokens
    DROP CONSTRAINT ck_ingress_access_tokens_issuer,
    DROP CONSTRAINT fk_ingress_access_tokens_deployment_group_id_deployment_groups,
    DROP COLUMN deployment_group_id,
    ADD COLUMN unexpiring_id uuid GENERATED ALWAYS AS (CASE WHEN expires_at IS NULL THEN id END) STORED,
    ADD CONSTRAINT fk_ingress_access_tokens_unexpiring_id FOREIGN KEY (unexpiring_id)
        REFERENCES public.deployment_group_dependencies(access_token_id) DEFERRABLE INITIALLY DEFERRED;

CREATE INDEX ix_ingress_access_tokens_unexpiring_id ON public.ingress_access_tokens USING btree (unexpiring_id);
