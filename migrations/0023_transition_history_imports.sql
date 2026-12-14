-- Where the copy of the old scheduling histories stopped, one row for each old table, and the index
-- of the observations that the administrator reads without a target.

-- +goose Up

CREATE TABLE public.transition_history_imports (
    source character varying(64) NOT NULL,
    created_at timestamp with time zone,
    id uuid,
    skipped bigint DEFAULT 0 NOT NULL,
    completed_at timestamp with time zone,
    CONSTRAINT pk_transition_history_imports PRIMARY KEY (source),
    CONSTRAINT ck_transition_history_imports_skipped CHECK (skipped >= 0)
);

CREATE INDEX ix_runtime_observations_created_at ON public.runtime_observations USING btree (created_at DESC, id DESC);
