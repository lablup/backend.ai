-- The session and kernel migrations of this area do not map a session that is still running to
-- the runtime objects of v2. Stop before any of them runs while one is not finished: the
-- operator ends every session, then upgrades.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    unfinished_sessions bigint;
    unfinished_kernels bigint;
    session_ids text;
    kernel_ids text;
BEGIN
    SELECT count(*) INTO unfinished_sessions
    FROM public.sessions s
    WHERE upper(s.status) NOT IN ('TERMINATED', 'ERROR', 'CANCELLED');
    IF unfinished_sessions > 0 THEN
        SELECT string_agg(first.id::text, ', ' ORDER BY first.id) INTO session_ids
        FROM (
            SELECT s.id
            FROM public.sessions s
            WHERE upper(s.status) NOT IN ('TERMINATED', 'ERROR', 'CANCELLED')
            ORDER BY s.id
            LIMIT 20
        ) first;
        RAISE EXCEPTION '% sessions are not finished (first ids: %): end every session before the upgrade',
            unfinished_sessions, session_ids;
    END IF;

    SELECT count(*) INTO unfinished_kernels
    FROM public.kernels k
    WHERE upper(k.status) NOT IN ('TERMINATED', 'ERROR', 'CANCELLED');
    IF unfinished_kernels > 0 THEN
        SELECT string_agg(first.id::text, ', ' ORDER BY first.id) INTO kernel_ids
        FROM (
            SELECT k.id
            FROM public.kernels k
            WHERE upper(k.status) NOT IN ('TERMINATED', 'ERROR', 'CANCELLED')
            ORDER BY k.id
            LIMIT 20
        ) first;
        RAISE EXCEPTION '% kernels are not finished (first ids: %): end every session before the upgrade',
            unfinished_kernels, kernel_ids;
    END IF;
END
$$;
-- +goose StatementEnd
