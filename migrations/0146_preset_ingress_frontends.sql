-- BEP-1092: a deployment revision preset holds the ingress frontends of its deployments, a
-- target port and an ingress gateway group each, instead of the public setting. An open preset
-- takes the default public group and a closed one the default authenticated one, on no chosen
-- port. A preset with no setting is not specified. With no default group of a setting the file
-- stops. A purge of a group a preset lists is refused.

-- +goose Up

CREATE TABLE public.deployment_revision_preset_ingress_frontends (
    deployment_revision_preset_id uuid NOT NULL,
    position integer NOT NULL,
    target_port integer,
    ingress_gateway_group_id uuid NOT NULL,
    CONSTRAINT pk_deployment_revision_preset_ingress_frontends PRIMARY KEY (deployment_revision_preset_id, position),
    CONSTRAINT fk_deployment_revision_preset_ingress_frontends_preset_id FOREIGN KEY (deployment_revision_preset_id)
        REFERENCES public.deployment_revision_presets(id) ON DELETE CASCADE,
    CONSTRAINT fk_deployment_revision_preset_ingress_frontends_group_id FOREIGN KEY (ingress_gateway_group_id)
        REFERENCES public.ingress_gateway_groups(id),
    CONSTRAINT ck_deployment_revision_preset_ingress_frontends_target_port CHECK (target_port BETWEEN 1 AND 65535)
);

CREATE INDEX ix_deployment_revision_preset_ingress_frontends_group_id
    ON public.deployment_revision_preset_ingress_frontends USING btree (ingress_gateway_group_id);

ALTER TABLE public.deployment_revision_presets ADD COLUMN ingress_frontends_specified boolean NOT NULL DEFAULT false;

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
    listed bigint;
BEGIN
    SELECT string_agg(b.id::text || ' (' || b.purpose || ')', ', ' ORDER BY b.id) INTO bad
    FROM (
        SELECT p.id, CASE WHEN p.open_to_public THEN 'public' ELSE 'authenticated' END AS purpose
        FROM public.deployment_revision_presets p
        WHERE p.open_to_public IS NOT NULL
          AND NOT EXISTS (SELECT 1 FROM public.ingress_gateway_groups g
              WHERE g.is_default AND g.purpose = CASE WHEN p.open_to_public THEN 'public' ELSE 'authenticated' END)
        ORDER BY p.id
        LIMIT 20) b;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'deployment revision presets have no default ingress gateway group of their setting: %', bad;
    END IF;

    INSERT INTO public.deployment_revision_preset_ingress_frontends
        (deployment_revision_preset_id, position, ingress_gateway_group_id)
    SELECT p.id, 1, g.id
    FROM public.deployment_revision_presets p
    JOIN public.ingress_gateway_groups g
        ON g.is_default AND g.purpose = CASE WHEN p.open_to_public THEN 'public' ELSE 'authenticated' END
    WHERE p.open_to_public IS NOT NULL;
    GET DIAGNOSTICS listed = ROW_COUNT;

    UPDATE public.deployment_revision_presets SET ingress_frontends_specified = true WHERE open_to_public IS NOT NULL;

    IF listed > 0 THEN
        RAISE NOTICE '% deployment revision presets hold an ingress frontend of a default group', listed;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.deployment_revision_presets DROP COLUMN open_to_public;
