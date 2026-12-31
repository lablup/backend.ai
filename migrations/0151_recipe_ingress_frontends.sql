-- BEP-1092: a deployment recipe and a model deployment recipe take a list of ingress frontends,
-- a target port and an ingress gateway group each, instead of routePort. The groups are
-- references of the recipe: a deleted group leaves a deleted reference. A routePort becomes one
-- item on that port in the default authenticated group; with no default group and a recipe to
-- convert the file stops.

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
BEGIN
    SELECT g.id INTO default_group FROM public.ingress_gateway_groups g
    WHERE g.is_default AND g.purpose = 'authenticated';

    SELECT string_agg(b.id::text, ', ' ORDER BY b.id), count(*) INTO bad, listed
    FROM (
        SELECT v.recipe_id AS id FROM public.recipe_revisions v WHERE v.common_settings ? 'routePort'
        UNION
        SELECT v.recipe_id FROM public.recipe_configurations c
        JOIN public.recipe_revisions v ON v.id = c.revision_id
        WHERE c.settings ? 'routePort') b;
    IF listed = 0 THEN
        RETURN;
    END IF;
    IF default_group IS NULL THEN
        RAISE EXCEPTION 'recipes with a routePort have no default authenticated ingress gateway group: %',
            left(bad, 800);
    END IF;

    INSERT INTO public.recipe_references (revision_id, configuration_id, location, kind, ingress_gateway_group_id)
    SELECT v.id, NULL, 'ingressFrontends.0.ingressGatewayGroupId', 'ingress_gateway_group', default_group
    FROM public.recipe_revisions v
    WHERE jsonb_typeof(v.common_settings -> 'routePort') = 'number'
    UNION ALL
    SELECT c.revision_id, c.id, 'ingressFrontends.0.ingressGatewayGroupId', 'ingress_gateway_group', default_group
    FROM public.recipe_configurations c
    WHERE jsonb_typeof(c.settings -> 'routePort') = 'number';

    UPDATE public.recipe_revisions SET common_settings = (common_settings - 'routePort')
        || CASE WHEN jsonb_typeof(common_settings -> 'routePort') = 'number'
            THEN jsonb_build_object('ingressFrontends',
                jsonb_build_array(jsonb_build_object('targetPort', common_settings -> 'routePort')))
            ELSE '{}'::jsonb END
    WHERE common_settings ? 'routePort';

    UPDATE public.recipe_configurations SET settings = (settings - 'routePort')
        || CASE WHEN jsonb_typeof(settings -> 'routePort') = 'number'
            THEN jsonb_build_object('ingressFrontends',
                jsonb_build_array(jsonb_build_object('targetPort', settings -> 'routePort')))
            ELSE '{}'::jsonb END
    WHERE settings ? 'routePort';

    RAISE NOTICE '% recipes hold an ingress frontend of the default authenticated group instead of routePort', listed;
END
$$;
-- +goose StatementEnd
