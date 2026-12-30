-- BEP-1092: the default order of the ingress searches.

-- +goose Up

CREATE INDEX ix_ingresses_created_at ON public.ingresses USING btree (created_at, id);
