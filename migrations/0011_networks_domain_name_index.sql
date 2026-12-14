-- The worker looks up the networks of a domain before it purges the domain.

-- +goose Up

CREATE INDEX ix_networks_domain_name ON public.networks USING btree (domain_name);
