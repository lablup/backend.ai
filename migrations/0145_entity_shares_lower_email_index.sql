-- A share offered to an email address is found by the address in lower case: the duplicate check
-- and the received shares of a user compare it with lower(). `uq_entity_shares_live_email` stays
-- on the exact value, so a database that holds live shares of addresses that differ only in case
-- upgrades as it is.

-- +goose Up

CREATE INDEX ix_entity_shares_lower_recipient_email ON public.entity_shares USING btree (lower((recipient_email)::text));
