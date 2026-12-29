-- BEP-1092: the orders of the search of the access tokens of an ingress frontend.

-- +goose Up

CREATE INDEX ix_ingress_access_tokens_created_at ON public.ingress_access_tokens USING btree (created_at, id);
CREATE INDEX ix_ingress_access_tokens_expires_at ON public.ingress_access_tokens USING btree (expires_at, id);
CREATE INDEX ix_ingress_access_tokens_expires_at_desc ON public.ingress_access_tokens USING btree (expires_at DESC NULLS LAST, id DESC);
