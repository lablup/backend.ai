-- The values of the whole installation that a superadmin changes while the servers run
-- (BEP-1108). The table holds one row, which this file creates.

-- +goose Up

CREATE TABLE public.global_settings (
    id boolean DEFAULT true NOT NULL,
    max_access_token_lifetime_days integer DEFAULT 365 NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_global_settings PRIMARY KEY (id),
    CONSTRAINT ck_global_settings_single CHECK (id),
    CONSTRAINT ck_global_settings_max_access_token_lifetime_days CHECK (max_access_token_lifetime_days BETWEEN 1 AND 3650)
);

INSERT INTO public.global_settings (id) VALUES (true);
