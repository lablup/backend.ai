-- BEP-1092: a deployment that is not terminated gets the ingress backend and frontend of its
-- route, in the default public group when it is open to the public and in the default
-- authenticated one otherwise, whether or not its domain and project may use the group. The
-- frontend waits for the worker and takes the name of its id and the shared port 443. A
-- deployment has one when the current or the target revision has an HTTP or preopen route port,
-- or names a runtime variant and has no port yet. One whose termination is requested has none.

-- +goose Up

-- The route port of a revision is route_port when the revision has it, and its first port
-- otherwise. protocol is null for a revision with no port.
CREATE TEMPORARY TABLE pg_temp.deployment_routes ON COMMIT DROP AS
SELECT d.id AS deployment_id, d.route_port, d.open_to_public, p.protocol,
    p.protocol IS NULL AND EXISTS (
        SELECT 1 FROM public.model_revisions m
        WHERE m.deployment_revision_id = v.id AND m.runtime_variant_id IS NOT NULL) AS pending
FROM public.deployments d
LEFT JOIN public.replica_groups g ON g.id = d.primary_replica_group_id
JOIN public.deployment_revisions v ON v.id = g.current_revision_id OR v.id = d.target_revision_id
LEFT JOIN LATERAL (
    SELECT r.protocol
    FROM public.deployment_revision_ports r
    WHERE r.deployment_revision_id = v.id
    ORDER BY (r.port IS NOT DISTINCT FROM d.route_port) DESC, r.position
    LIMIT 1) p ON true
WHERE d.state <> 'terminated' AND d.desired_state <> 'terminated';

CREATE TEMPORARY TABLE pg_temp.deployment_addresses ON COMMIT DROP AS
SELECT r.deployment_id, r.route_port, i.id AS ingress_group_id,
    public.uuid_generate_v7() AS backend_id, public.uuid_generate_v7() AS frontend_id
FROM (
    SELECT DISTINCT deployment_id, route_port, open_to_public
    FROM pg_temp.deployment_routes
    WHERE protocol IN ('http', 'preopen') OR pending) r
JOIN public.ingress_groups i
    ON i.is_default AND i.purpose = CASE WHEN r.open_to_public THEN 'public' ELSE 'authenticated' END;

INSERT INTO public.ingress_backends (id, entity_type, entity_id, port)
SELECT backend_id, 'deployment', deployment_id, route_port FROM pg_temp.deployment_addresses;

INSERT INTO public.ingress_frontends (id, ingress_backend_id, ingress_group_id, subdomain, port)
SELECT frontend_id, backend_id, ingress_group_id, replace(frontend_id::text, '-', ''), 443
FROM pg_temp.deployment_addresses;

INSERT INTO public.ingress_frontend_subdomains (ingress_group_id, subdomain, ingress_frontend_id)
SELECT ingress_group_id, replace(frontend_id::text, '-', ''), frontend_id FROM pg_temp.deployment_addresses;

INSERT INTO public.ingress_frontend_ports (ingress_group_id, port, ingress_frontend_id)
SELECT ingress_group_id, 443, frontend_id FROM pg_temp.deployment_addresses;

-- +goose StatementBegin
DO $$
DECLARE
    made bigint;
    skipped bigint;
BEGIN
    SELECT count(*) INTO made FROM pg_temp.deployment_addresses;
    SELECT count(DISTINCT r.deployment_id) INTO skipped
    FROM pg_temp.deployment_routes r
    WHERE r.protocol IS NOT NULL
      AND NOT EXISTS (SELECT 1 FROM pg_temp.deployment_addresses a WHERE a.deployment_id = r.deployment_id);
    IF made > 0 THEN
        RAISE NOTICE '% deployments got an ingress frontend of a default group', made;
    END IF;
    IF skipped > 0 THEN
        RAISE NOTICE '% deployments got no ingress frontend: their route port is not HTTP', skipped;
    END IF;
END
$$;
-- +goose StatementEnd
