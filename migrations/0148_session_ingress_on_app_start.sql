-- +goose Up
-- sessions.ingress_on_app_start: whether the start of an app of the session makes its ingress
-- (BEP-1092). A session created with an empty list of ingress frontends is false; a list left out,
-- as of every existing session, is true.
ALTER TABLE public.sessions
    ADD COLUMN ingress_on_app_start boolean NOT NULL DEFAULT true;
