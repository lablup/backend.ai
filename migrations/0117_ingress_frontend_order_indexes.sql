-- BEP-1092: the orders of the searches of ingress frontends.

-- +goose Up

CREATE INDEX ix_ingress_frontends_created_at ON public.ingress_frontends USING btree (created_at, id);
CREATE INDEX ix_ingress_frontends_subdomain ON public.ingress_frontends USING btree (subdomain, id);
CREATE INDEX ix_ingress_frontends_port ON public.ingress_frontends USING btree (port, id);
CREATE INDEX ix_ingress_frontends_state ON public.ingress_frontends USING btree (state, id);
