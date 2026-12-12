-- The lease of the worker and the retry record of the reconcile layer (BEP-1087).

-- +goose Up

-- One row per lease name. A holder takes an expired row by raising term; a write of the worker
-- carries the term it holds. A row is never deleted; Release expires it.
CREATE TABLE public.leases (
    name character varying(64) NOT NULL,
    holder character varying(255) NOT NULL,
    term bigint NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    CONSTRAINT pk_leases PRIMARY KEY (name)
);

-- The retry state of one reconcile target: one row per target, with no foreign key. It is
-- internal to the worker and the API does not return it. The purge transaction deletes the
-- row of the purged target.
CREATE TABLE public.reconcile_retries (
    target_type character varying(64) NOT NULL,
    target_id uuid NOT NULL,
    attempts integer NOT NULL,
    next_attempt_at timestamp with time zone NOT NULL,
    state character varying(32) NOT NULL,
    phase character varying(64) NOT NULL,
    error_code character varying(128),
    message text,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_reconcile_retries PRIMARY KEY (target_type, target_id),
    CONSTRAINT ck_reconcile_retries_attempts CHECK (attempts >= 1)
);
