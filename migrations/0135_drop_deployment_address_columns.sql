-- BEP-1092: the public setting, the route port and the address of a deployment are those of its
-- ingress frontends (0124), so the columns of them are dropped. It stops on a deployment that is
-- not terminating, has an HTTP or preopen route port or a model with ports to fill, keeps a
-- public setting or a route port in its columns and has no ingress frontend: the value is in no
-- other place.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    total bigint;
    bad text;
    dropped bigint;
    urls bigint;
BEGIN
    WITH kept AS (
        SELECT d.id, d.state, d.desired_state, d.route_port, d.primary_replica_group_id, d.target_revision_id
        FROM public.deployments d
        WHERE (d.open_to_public OR d.route_port IS NOT NULL)
          AND NOT EXISTS (
              SELECT 1 FROM public.ingress_backends b
              JOIN public.ingress_frontends f ON f.ingress_backend_id = b.id
              WHERE b.entity_type = 'deployment' AND b.entity_id = d.id)
    ),
    -- The deployments 0124 gives a frontend, by the same rule.
    unmoved AS (
        SELECT DISTINCT d.id
        FROM kept d
        LEFT JOIN public.replica_groups g ON g.id = d.primary_replica_group_id
        JOIN public.deployment_revisions v ON v.id = g.current_revision_id OR v.id = d.target_revision_id
        LEFT JOIN LATERAL (
            SELECT r.protocol
            FROM public.deployment_revision_ports r
            WHERE r.deployment_revision_id = v.id
            ORDER BY (r.port IS NOT DISTINCT FROM d.route_port) DESC, r.position
            LIMIT 1) p ON true
        WHERE d.state <> 'terminated' AND d.desired_state <> 'terminated'
          AND (p.protocol IN ('http', 'preopen') OR (p.protocol IS NULL AND EXISTS (
              SELECT 1 FROM public.model_revisions m
              WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL)))
    )
    SELECT (SELECT count(*) FROM unmoved),
        (SELECT string_agg(u.id::text, ', ' ORDER BY u.id) FROM (SELECT id FROM unmoved ORDER BY id LIMIT 20) u),
        (SELECT count(*) FROM kept)
    INTO total, bad, dropped;

    IF total > 0 THEN
        RAISE EXCEPTION '% deployments keep a public setting or a route port and have no ingress frontend: %', total, bad;
    END IF;
    IF dropped > 0 THEN
        RAISE NOTICE '% deployments with no ingress frontend lose their public setting and route port', dropped;
    END IF;
    -- An address a frontend of the deployment has stays there.
    SELECT count(*) INTO urls FROM public.deployments d
    WHERE d.url IS NOT NULL
      AND NOT EXISTS (
          SELECT 1 FROM public.ingress_backends b
          JOIN public.ingress_frontends f ON f.ingress_backend_id = b.id
          WHERE b.entity_type = 'deployment' AND b.entity_id = d.id AND f.url = d.url);
    IF urls > 0 THEN
        RAISE NOTICE '% deployment addresses that no ingress frontend holds are dropped', urls;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.deployments
    DROP COLUMN open_to_public,
    DROP COLUMN route_port,
    DROP COLUMN route_changed_at,
    DROP COLUMN url;
