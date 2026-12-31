-- BEP-1092: the stored values of a deployment group component hold the ingress frontends of its
-- deployment, a target port and an ingress gateway group each, instead of the public setting and
-- the route port. An open component takes the default public group and one with a chosen port the
-- default authenticated one, on the chosen port. A component with neither is not specified, null.
-- A component whose port is not HTTP or preopen gets no frontend, an empty list. With no default
-- group of the setting, a waiting component stops the file, so that it is not made with no
-- address, and any other gets an empty list. A waiting component whose route port is not one of
-- the ports of its revision stops the file too: the worker does not make it. Another such
-- component is converted as it is, and one with no port has no route port to compare.
-- Only a component the worker still makes stops the file: its group is creating or ready, and
-- is to be ready.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
    listed bigint;
    no_http bigint;
    no_group bigint;
BEGIN
    SELECT string_agg(b.id::text, ', ' ORDER BY b.id) INTO bad
    FROM (
        SELECT c.id
        FROM public.deployment_group_components c
        WHERE (c.spec -> 'Version') IS DISTINCT FROM '1'::jsonb
           OR jsonb_typeof(c.spec -> 'Deployment') IS DISTINCT FROM 'object'
           OR (c.spec -> 'Deployment') ? 'Frontends'
           OR COALESCE(jsonb_typeof(c.spec -> 'Deployment' -> 'OpenToPublic'), 'null') NOT IN ('null', 'boolean')
           OR CASE COALESCE(jsonb_typeof(c.spec -> 'Deployment' -> 'RoutePort'), 'null')
                  WHEN 'null' THEN false
                  WHEN 'number' THEN (c.spec -> 'Deployment' ->> 'RoutePort')::numeric NOT BETWEEN 1 AND 65535
                      OR (c.spec -> 'Deployment' ->> 'RoutePort')::numeric % 1 <> 0
                  ELSE true
              END
           OR COALESCE(jsonb_typeof(c.spec -> 'Revision' -> 'Ports'), 'null') NOT IN ('null', 'array')
           OR EXISTS (
               SELECT 1
               FROM jsonb_array_elements(CASE WHEN jsonb_typeof(c.spec -> 'Revision' -> 'Ports') = 'array'
                   THEN c.spec -> 'Revision' -> 'Ports' ELSE '[]'::jsonb END) AS e(value)
               -- The branches of a CASE are evaluated in order, so no cast runs on another form.
               WHERE CASE
                   WHEN jsonb_typeof(e.value) IS DISTINCT FROM 'object' THEN true
                   WHEN jsonb_typeof(e.value -> 'Protocol') IS DISTINCT FROM 'string' THEN true
                   WHEN jsonb_typeof(e.value -> 'Port') IS DISTINCT FROM 'number' THEN true
                   ELSE (e.value ->> 'Port')::numeric NOT BETWEEN 1 AND 65535 OR (e.value ->> 'Port')::numeric % 1 <> 0
               END)
        ORDER BY c.id
        LIMIT 20) b;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'the stored values of deployment group components cannot be converted: %', bad;
    END IF;

    -- The protocol is that of the chosen port, and of the first port when the values have none.
    CREATE TEMPORARY TABLE pg_temp.component_addresses ON COMMIT DROP AS
    SELECT c.id, s.open, s.route_port, p.protocol IS NOT DISTINCT FROM 'http' OR p.protocol IS NOT DISTINCT FROM 'preopen' AS http,
        g.id AS group_id, COALESCE(p.port <> s.route_port, false) AS port_missing
    FROM public.deployment_group_components c
    CROSS JOIN LATERAL (
        SELECT COALESCE((c.spec -> 'Deployment' ->> 'OpenToPublic')::boolean, false) AS open,
            (c.spec -> 'Deployment' ->> 'RoutePort')::numeric::integer AS route_port) s
    LEFT JOIN LATERAL (
        SELECT e.value ->> 'Protocol' AS protocol, (e.value ->> 'Port')::numeric AS port
        FROM jsonb_array_elements(CASE WHEN jsonb_typeof(c.spec -> 'Revision' -> 'Ports') = 'array'
            THEN c.spec -> 'Revision' -> 'Ports' ELSE '[]'::jsonb END) WITH ORDINALITY AS e(value, position)
        ORDER BY ((e.value ->> 'Port')::numeric IS NOT DISTINCT FROM s.route_port) DESC, e.position
        LIMIT 1) p ON true
    LEFT JOIN public.ingress_gateway_groups g
        ON g.is_default AND g.purpose = CASE WHEN s.open THEN 'public' ELSE 'authenticated' END;

    SELECT string_agg(b.id::text || ' (port ' || b.route_port || ')', ', ' ORDER BY b.id) INTO bad
    FROM (
        SELECT a.id, a.route_port
        FROM pg_temp.component_addresses a
        JOIN public.deployment_group_components c ON c.id = a.id
        JOIN public.deployment_groups dg ON dg.id = c.deployment_group_id
        WHERE c.state = 'waiting' AND dg.state IN ('creating', 'ready') AND dg.desired_state = 'ready' AND a.port_missing
        ORDER BY a.id
        LIMIT 20) b;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'the route port of waiting deployment group components is not a port of their revision: %', bad;
    END IF;

    SELECT string_agg(b.id::text || ' (' || b.purpose || ')', ', ' ORDER BY b.id) INTO bad
    FROM (
        SELECT a.id, CASE WHEN a.open THEN 'public' ELSE 'authenticated' END AS purpose
        FROM pg_temp.component_addresses a
        JOIN public.deployment_group_components c ON c.id = a.id
        JOIN public.deployment_groups dg ON dg.id = c.deployment_group_id
        WHERE c.state = 'waiting' AND dg.state IN ('creating', 'ready') AND dg.desired_state = 'ready' AND (a.open OR a.route_port IS NOT NULL) AND a.http AND a.group_id IS NULL
        ORDER BY a.id
        LIMIT 20) b;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'waiting deployment group components have no default ingress gateway group of their setting: %', bad;
    END IF;

    UPDATE public.deployment_group_components c
    SET spec = jsonb_set(jsonb_set(c.spec, '{Version}', '2'), '{Deployment}',
        ((c.spec -> 'Deployment') - 'OpenToPublic' - 'RoutePort') || jsonb_build_object('Frontends',
            CASE
                WHEN NOT a.open AND a.route_port IS NULL THEN NULL
                WHEN a.http AND a.group_id IS NOT NULL
                    THEN jsonb_build_array(jsonb_build_object('TargetPort', a.route_port, 'GroupID', a.group_id))
                ELSE '[]'::jsonb
            END))
    FROM pg_temp.component_addresses a
    WHERE a.id = c.id;

    SELECT count(*) FILTER (WHERE a.http AND a.group_id IS NOT NULL),
        count(*) FILTER (WHERE NOT a.http),
        count(*) FILTER (WHERE a.http AND a.group_id IS NULL)
    INTO listed, no_http, no_group
    FROM pg_temp.component_addresses a
    WHERE a.open OR a.route_port IS NOT NULL;
    IF listed > 0 THEN
        RAISE NOTICE '% deployment group components hold an ingress frontend of a default group', listed;
    END IF;
    IF no_http > 0 THEN
        RAISE NOTICE '% deployment group components get no ingress frontend: their port is not HTTP', no_http;
    END IF;
    IF no_group > 0 THEN
        RAISE NOTICE '% deployment group components get no ingress frontend: there is no default group of their setting', no_group;
    END IF;
END
$$;
-- +goose StatementEnd
