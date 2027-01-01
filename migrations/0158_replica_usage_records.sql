-- The usage records of a replica that runs without a session, and the time up to which its usage
-- is recorded. A usage record belongs to a kernel of a session or to a replica. It changes no row:
-- the records that exist stay those of their kernels.
--
-- Apply it with the manager and the worker stopped: it holds an ACCESS EXCLUSIVE lock on
-- kernel_usage_records, the largest table, and on replicas until the commit, the validation of
-- the check and the build of its index included.

-- +goose Up

ALTER TABLE public.replicas
    ADD COLUMN last_observed_at timestamp with time zone;

CREATE INDEX ix_replicas_terminated_at ON public.replicas USING btree (terminated_at) WHERE runtime_id IS NOT NULL;

-- No foreign key, as kernel_id and session_id have none: a record stays when its replica is gone.
ALTER TABLE public.kernel_usage_records
    ALTER COLUMN kernel_id DROP NOT NULL,
    ALTER COLUMN session_id DROP NOT NULL,
    ADD COLUMN replica_id uuid,
    ADD CONSTRAINT ck_kernel_usage_records_subject CHECK (
        (kernel_id IS NOT NULL AND session_id IS NOT NULL AND replica_id IS NULL)
        OR (kernel_id IS NULL AND session_id IS NULL AND replica_id IS NOT NULL));

CREATE INDEX ix_kernel_usage_records_replica_id ON public.kernel_usage_records USING btree (replica_id) WHERE replica_id IS NOT NULL;
