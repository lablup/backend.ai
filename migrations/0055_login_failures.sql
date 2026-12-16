-- The failed logins of a login name, as main keeps them in the session store (the key
-- `login_history_<name>`): one row for each name, the count of the failures, and the time the
-- count is forgotten. A name is blocked while `fail_count` is the allowed count or more and
-- `expires_at` is in the future. The name is the text the login request carries, so a name that
-- belongs to no user is counted too.

-- +goose Up

CREATE TABLE public.login_failures (
    login_name character varying NOT NULL,
    fail_count integer NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT pk_login_failures PRIMARY KEY (login_name),
    CONSTRAINT ck_login_failures_fail_count CHECK (fail_count > 0)
);

CREATE INDEX ix_login_failures_expires_at ON public.login_failures USING btree (expires_at);
