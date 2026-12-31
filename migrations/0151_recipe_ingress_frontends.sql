-- BEP-1092: a deployment recipe and a model deployment recipe take a list of ingress frontends,
-- a target port and an ingress gateway group each, instead of routePort. The groups are
-- references of the recipe: a deleted group leaves a deleted reference. A routePort becomes one
-- item on that port in the default authenticated group, and an empty list where the port is one
-- of the ports of a configuration with a protocol other than HTTP or PREOPEN. With no default group and an
-- item to write the file stops.

-- +goose Up

ALTER TABLE public.recipe_references
    ADD COLUMN ingress_gateway_group_id uuid,
    ADD CONSTRAINT fk_recipe_references_ingress_gateway_group_id FOREIGN KEY (ingress_gateway_group_id)
        REFERENCES public.ingress_gateway_groups(id) ON DELETE SET NULL,
    DROP CONSTRAINT ck_recipe_references_kind,
    ADD CONSTRAINT ck_recipe_references_kind
        CHECK (kind IN ('image', 'runtime_variant', 'runtime_variant_preset', 'vfolder', 'ingress_gateway_group')),
    DROP CONSTRAINT ck_recipe_references_target,
    ADD CONSTRAINT ck_recipe_references_target CHECK (
        (image_id IS NULL OR kind = 'image')
        AND (runtime_variant_id IS NULL OR kind = 'runtime_variant')
        AND (runtime_variant_preset_id IS NULL OR kind = 'runtime_variant_preset')
        AND (vfolder_id IS NULL OR kind = 'vfolder')
        AND (ingress_gateway_group_id IS NULL OR kind = 'ingress_gateway_group'));

CREATE INDEX ix_recipe_references_ingress_gateway_group_id
    ON public.recipe_references USING btree (ingress_gateway_group_id);

-- +goose StatementBegin
DO $$
DECLARE
    default_group uuid;
    bad text;
    listed bigint;
    empty bigint;
BEGIN
    -- The route port of each configuration and whether its ports, the configuration laid over
    -- the common settings, have it with a protocol other than HTTP or PREOPEN.
    CREATE TEMPORARY TABLE pg_temp.route_ports ON COMMIT DROP AS
    SELECT v.recipe_id, v.id AS revision_id, c.id AS configuration_id,
        COALESCE(c.settings ? 'routePort', false) AS own,
        COALESCE(c.settings -> 'routePort', v.common_settings -> 'routePort') AS port,
        COALESCE(jsonb_path_exists(
            COALESCE(c.settings #> '{initialRevision,ports}', v.common_settings #> '{initialRevision,ports}'),
            '$[*] ? (@.port == $port && @.protocol != "HTTP" && @.protocol != "PREOPEN")',
            jsonb_build_object('port', COALESCE(c.settings -> 'routePort', v.common_settings -> 'routePort'))),
            false) AS closed
    FROM public.recipe_revisions v
    LEFT JOIN public.recipe_configurations c ON c.revision_id = v.id
    WHERE jsonb_typeof(COALESCE(c.settings -> 'routePort', v.common_settings -> 'routePort')) = 'number';

    -- The common settings say what the configurations that take its route port agree on, else
    -- what its own ports say.
    CREATE TEMPORARY TABLE pg_temp.common_route_ports ON COMMIT DROP AS
    SELECT v.recipe_id, v.id AS revision_id, v.common_settings -> 'routePort' AS port, COALESCE(
        (SELECT CASE WHEN bool_and(r.closed) = bool_or(r.closed) THEN bool_and(r.closed) END
            FROM pg_temp.route_ports r WHERE r.revision_id = v.id AND NOT r.own),
        jsonb_path_exists(v.common_settings #> '{initialRevision,ports}', '$[*] ? (@.port == $port && @.protocol != "HTTP" && @.protocol != "PREOPEN")',
            jsonb_build_object('port', v.common_settings -> 'routePort')),
        false) AS closed
    FROM public.recipe_revisions v
    WHERE jsonb_typeof(v.common_settings -> 'routePort') = 'number';

    -- The configurations that hold a list of their own.
    CREATE TEMPORARY TABLE pg_temp.configuration_route_ports ON COMMIT DROP AS
    SELECT r.recipe_id, r.configuration_id, r.port, r.closed
    FROM pg_temp.route_ports r
    LEFT JOIN pg_temp.common_route_ports m ON m.revision_id = r.revision_id
    WHERE r.configuration_id IS NOT NULL AND (r.own OR r.closed IS DISTINCT FROM m.closed);

    SELECT g.id INTO default_group FROM public.ingress_gateway_groups g
    WHERE g.is_default AND g.purpose = 'authenticated';
    SELECT string_agg(b.recipe_id::text, ', ' ORDER BY b.recipe_id) INTO bad
    FROM (
        SELECT recipe_id FROM pg_temp.common_route_ports WHERE NOT closed
        UNION
        SELECT recipe_id FROM pg_temp.configuration_route_ports WHERE NOT closed) b;
    IF bad IS NOT NULL AND default_group IS NULL THEN
        RAISE EXCEPTION 'recipes with a routePort have no default authenticated ingress gateway group: %',
            left(bad, 800);
    END IF;

    SELECT count(DISTINCT recipe_id), count(DISTINCT recipe_id) FILTER (WHERE closed) INTO listed, empty
    FROM (
        SELECT recipe_id, closed FROM pg_temp.common_route_ports
        UNION ALL
        SELECT recipe_id, closed FROM pg_temp.configuration_route_ports) b;

    UPDATE public.recipe_revisions v SET common_settings = (v.common_settings - 'routePort')
        || jsonb_build_object('ingressFrontends', CASE WHEN m.closed THEN '[]'::jsonb
            ELSE jsonb_build_array(jsonb_build_object('targetPort', m.port)) END)
    FROM pg_temp.common_route_ports m
    WHERE m.revision_id = v.id;

    UPDATE public.recipe_configurations c SET settings = (c.settings - 'routePort')
        || jsonb_build_object('ingressFrontends', CASE WHEN w.closed THEN '[]'::jsonb
            ELSE jsonb_build_array(jsonb_build_object('targetPort', w.port)) END)
    FROM pg_temp.configuration_route_ports w
    WHERE w.configuration_id = c.id;

    -- A null routePort says nothing.
    UPDATE public.recipe_revisions SET common_settings = common_settings - 'routePort' WHERE common_settings ? 'routePort';
    UPDATE public.recipe_configurations SET settings = settings - 'routePort' WHERE settings ? 'routePort';

    INSERT INTO public.recipe_references (revision_id, configuration_id, location, kind, ingress_gateway_group_id)
    SELECT v.id, NULL, 'ingressFrontends.0.ingressGatewayGroupId', 'ingress_gateway_group', default_group
    FROM public.recipe_revisions v
    WHERE jsonb_array_length(v.common_settings -> 'ingressFrontends') = 1
    UNION ALL
    SELECT c.revision_id, c.id, 'ingressFrontends.0.ingressGatewayGroupId', 'ingress_gateway_group', default_group
    FROM public.recipe_configurations c
    WHERE jsonb_array_length(c.settings -> 'ingressFrontends') = 1;

    IF listed > 0 THEN
        RAISE NOTICE '% recipes hold ingressFrontends instead of routePort, % of them with an empty list as the port is not HTTP or preopen',
            listed, empty;
    END IF;
END
$$;
-- +goose StatementEnd
