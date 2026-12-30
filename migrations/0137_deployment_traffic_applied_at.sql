-- BEP-1092: the next step of a rollout counts from the time the ratio was applied to the
-- addresses of the deployment. NULL until it is recorded. A ratio written before this file, with
-- no frontend waiting, is recorded here: a later write of an address would take a later time.

-- +goose Up

ALTER TABLE public.deployments ADD COLUMN traffic_applied_at timestamp with time zone;

-- +goose StatementBegin
DO $$
BEGIN
    UPDATE public.deployments d
    SET traffic_applied_at = GREATEST(w.at, (
        SELECT max(f.changed_at) FROM public.ingress_backends b JOIN public.ingress_frontends f ON f.ingress_id = b.ingress_id
        WHERE b.entity_type = 'deployment' AND b.entity_id = d.id))
    FROM (SELECT deployment_id, max(traffic_weight_changed_at) AS at FROM public.replica_groups GROUP BY deployment_id) w
    WHERE d.id = w.deployment_id AND w.at IS NOT NULL
        AND NOT EXISTS (
            SELECT 1 FROM public.ingress_backends b JOIN public.ingress_frontends f ON f.ingress_id = b.ingress_id AND f.state = 'pending'
            WHERE b.entity_type = 'deployment' AND b.entity_id = d.id);
END
$$;
-- +goose StatementEnd
