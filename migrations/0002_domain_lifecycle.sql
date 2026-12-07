-- The lifecycle columns of domains (BEP-1086, BEP-1087) and the transition history of
-- every entity (BEP-1095).

-- +goose Up

-- desired_state is the request of the API, state is the progress the worker records.
-- A domain that was not active before this migration starts as deleted (BEP-1086,
-- "Existing inactive rows"). The defaults only fill the existing rows.
ALTER TABLE public.domains
    ADD COLUMN desired_state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN deleted_at timestamp with time zone;

UPDATE public.domains
SET desired_state = 'deleted', state = 'deleted', deleted_at = now()
WHERE NOT is_active;

ALTER TABLE public.domains
    ALTER COLUMN desired_state DROP DEFAULT,
    ALTER COLUMN state DROP DEFAULT,
    ADD CONSTRAINT ck_domains_desired_state CHECK (desired_state IN ('ready', 'deleted', 'purged')),
    ADD CONSTRAINT ck_domains_state CHECK (state IN ('ready', 'deleted', 'purging')),
    ADD CONSTRAINT ck_domains_deleted_at CHECK ((desired_state = 'ready') = (deleted_at IS NULL));

-- The order of the search: the default order is created_at DESC, the id is the last key.
CREATE INDEX ix_domains_created_at ON public.domains USING btree (created_at, id);
CREATE INDEX ix_domains_updated_at ON public.domains USING btree (updated_at, id);

-- One history table for the requests and the states of every entity and field. A row is
-- never updated except to merge repeated failures (BEP-1095). The table is partitioned by
-- month of created_at; the worker creates the partition of the next month ahead.
CREATE TABLE public.transition_history (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    target_type character varying(64) NOT NULL,
    target_id uuid NOT NULL,
    category character varying(16) NOT NULL,
    from_state character varying(32),
    to_state character varying(32) NOT NULL,
    actor_type character varying(16),
    actor_id uuid,
    phase character varying(64),
    result character varying(16) NOT NULL,
    error_code character varying(128),
    message text,
    attempts integer DEFAULT 1 NOT NULL,
    sub_steps jsonb,
    CONSTRAINT pk_transition_history PRIMARY KEY (created_at, id),
    CONSTRAINT ck_transition_history_category CHECK (category IN ('request', 'lifecycle', 'health')),
    CONSTRAINT ck_transition_history_actor_type CHECK (actor_type IN ('user', 'worker')),
    CONSTRAINT ck_transition_history_result CHECK (result IN ('success', 'failure')),
    CONSTRAINT ck_transition_history_attempts CHECK (attempts >= 1)
) PARTITION BY RANGE (created_at);

CREATE INDEX ix_transition_history_target ON public.transition_history USING btree (target_id, created_at DESC, id DESC);

-- The months from 2026-01 to 2028-12, in UTC.
-- +goose StatementBegin
DO $$
DECLARE
    month date;
BEGIN
    FOR month IN SELECT generate_series(date '2026-01-01', date '2028-12-01', interval '1 month')::date LOOP
        EXECUTE format(
            'CREATE TABLE public.%I PARTITION OF public.transition_history FOR VALUES FROM (%L) TO (%L)',
            'transition_history_' || to_char(month, 'YYYY_MM'),
            to_char(month, 'YYYY-MM-DD') || ' 00:00:00+00',
            to_char(month + interval '1 month', 'YYYY-MM-DD') || ' 00:00:00+00'
        );
    END LOOP;
END
$$;
-- +goose StatementEnd
