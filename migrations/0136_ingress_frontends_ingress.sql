-- BEP-1092: an ingress frontend is an address of an ingress, so it refers to the ingress and no
-- longer to the backend. Each one takes the ingress of its backend. The ids, addresses, names,
-- ports, tokens and logins stay as they are.
--
-- It stops on a frontend whose backend has no row, which only a write around the foreign key
-- leaves.
--
-- Stop the manager and the worker: the old ones read and write `ingress_backend_id`.

-- +goose Up

ALTER TABLE public.ingress_frontends ADD COLUMN ingress_id uuid;

UPDATE public.ingress_frontends f SET ingress_id = b.ingress_id
FROM public.ingress_backends b
WHERE b.id = f.ingress_backend_id;

-- +goose StatementBegin
DO $$
DECLARE
    broken text;
BEGIN
    SELECT pg_catalog.string_agg(id::text, ', ' ORDER BY id) INTO broken
    FROM public.ingress_frontends
    WHERE ingress_id IS NULL;
    IF broken IS NOT NULL THEN
        RAISE EXCEPTION 'ingress frontends whose ingress backend has no row: %', broken;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.ingress_frontends
    DROP CONSTRAINT uq_ingress_frontends_backend_id_ingress_gateway_group_id,
    DROP CONSTRAINT fk_ingress_frontends_ingress_backend_id_ingress_backends,
    DROP COLUMN ingress_backend_id,
    ALTER COLUMN ingress_id SET NOT NULL,
    ADD CONSTRAINT uq_ingress_frontends_ingress_id_ingress_gateway_group_id UNIQUE (ingress_id, ingress_gateway_group_id),
    ADD CONSTRAINT fk_ingress_frontends_ingress_id_ingresses FOREIGN KEY (ingress_id) REFERENCES public.ingresses(id);
