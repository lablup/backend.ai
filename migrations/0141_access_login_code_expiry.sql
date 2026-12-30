-- BEP-1092: the worker deletes the access logins whose code expired unused, and finds them by the
-- expiry. A used code has no expiry and is not in the index.

-- +goose Up

CREATE INDEX ix_ingress_access_logins_code_expires_at ON public.ingress_access_logins USING btree (code_expires_at)
    WHERE code_expires_at IS NOT NULL;
