-- Needs the session migration first: it fills sessions.replica_id. `0051_deployments.sql`
-- keeps replicas.session for this file. The sessions are all finished when it runs, so no replica is
-- left terminating for a session that is still alive.

-- +goose Up

-- The session migration decides sessions.replica_id (it clears the duplicates and reports them), so a
-- difference from replicas.session is counted, not an error.
-- +goose StatementBegin
DO $$
DECLARE
    different bigint;
BEGIN
    SELECT pg_catalog.count(*) INTO different FROM public.replicas r JOIN public.sessions s ON s.id = r.session
    WHERE s.replica_id IS NOT NULL AND s.replica_id <> r.id;
    RAISE NOTICE '% replicas have a session whose replica_id is another replica', different;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.replicas DROP COLUMN session;

ALTER TABLE public.sessions RENAME CONSTRAINT fk_sessions_replica_id_routings TO fk_sessions_replica_id_replicas;
