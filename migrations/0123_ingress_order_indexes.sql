-- BEP-1092: the default order of the searches of ingress groups and ingresses.

-- +goose Up

CREATE INDEX ix_ingress_groups_created_at ON public.ingress_groups USING btree (created_at, id);
CREATE INDEX ix_ingresses_created_at ON public.ingresses USING btree (created_at, id);
