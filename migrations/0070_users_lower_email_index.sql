-- The login compares the email of an account with the emails of the users in lower case
-- (BEP-1101, trusted_email_link and the conflict rule of a creation). `uq_users_email` is on the
-- exact value, so two users can differ only in case: the index is not unique.

-- Apply it with the manager and the worker stopped: building an index on a large table blocks the
-- writes to it.

-- +goose Up

CREATE INDEX ix_users_lower_email ON public.users USING btree (lower((email)::text));
