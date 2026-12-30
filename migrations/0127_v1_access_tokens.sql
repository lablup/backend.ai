-- BEP-1092: the hash of each JWT of main that 0051 saved becomes an access token of one ingress
-- frontend of its deployment, the one its url is of (ingressfrontend.PublicAddressOf). Expired
-- ones and those of a deployment with no ingress frontend are left out and counted. A JWT with no
-- expiry gets the longest lifetime of an access token, 365 days. No message holds a hash.

-- +goose Up

-- A database that applied 0051 before it saved the hashes has no table.
CREATE TABLE IF NOT EXISTS public.v1_access_token_hashes (
    deployment_id uuid NOT NULL,
    token_hash bytea NOT NULL,
    expires_at timestamp with time zone
);

-- +goose StatementBegin
DO $$
DECLARE
    moved bigint;
    repeated bigint;
    expired bigint;
    no_frontend bigint;
BEGIN
    -- Of one hash on one deployment, the one that expires last. 8760 hours is 365 days.
    WITH tokens AS MATERIALIZED (
        SELECT deployment_id, token_hash,
            max(COALESCE(expires_at, now() + interval '8760 hours')) AS expires_at,
            count(*) AS copies
        FROM public.v1_access_token_hashes
        GROUP BY deployment_id, token_hash
    ), frontends AS MATERIALIZED (
        -- The order of ingressfrontend.PublicAddressOf.
        SELECT DISTINCT ON (b.entity_id) b.entity_id AS deployment_id, f.id
        FROM public.ingress_backends b
        JOIN public.ingress_frontends f ON f.ingress_backend_id = b.id
        JOIN public.ingress_groups g ON g.id = f.ingress_group_id
        JOIN public.deployments d ON d.id = b.entity_id
        LEFT JOIN public.replica_groups r ON r.id = d.primary_replica_group_id
        LEFT JOIN public.deployment_revision_ports p
            ON p.deployment_revision_id = COALESCE(r.current_revision_id, d.target_revision_id) AND p.port = b.port
        WHERE b.entity_type = 'deployment' AND f.state <> 'releasing'
        ORDER BY b.entity_id,
            CASE WHEN b.port IS NULL THEN 0 WHEN p.position IS NOT NULL THEN 1 ELSE 2 END,
            COALESCE(p.position, 0), COALESCE(b.port, 0),
            f.url IS NULL, g.purpose = 'public', NOT g.is_default, f.id
    ), inserted AS (
        INSERT INTO public.ingress_access_tokens (ingress_frontend_id, token_hash, expires_at)
        SELECT f.id, t.token_hash, t.expires_at
        FROM tokens t JOIN frontends f ON f.deployment_id = t.deployment_id
        WHERE t.expires_at > now()
        ON CONFLICT (ingress_frontend_id, token_hash) DO NOTHING
        RETURNING 1
    )
    SELECT (SELECT count(*) FROM inserted),
        COALESCE(sum(t.copies - 1), 0),
        count(*) FILTER (WHERE t.expires_at <= now()),
        count(*) FILTER (WHERE t.expires_at > now() AND f.id IS NULL)
    INTO moved, repeated, expired, no_frontend
    FROM tokens t LEFT JOIN frontends f ON f.deployment_id = t.deployment_id;
    RAISE NOTICE 'moved % access tokens of main to ingress frontends', moved;
    RAISE NOTICE 'left out % repeated access tokens of main', repeated;
    RAISE NOTICE 'left out % expired access tokens of main', expired;
    RAISE NOTICE 'left out % access tokens of main of deployments without an ingress frontend', no_frontend;
END
$$;
-- +goose StatementEnd

DROP TABLE public.v1_access_token_hashes;
