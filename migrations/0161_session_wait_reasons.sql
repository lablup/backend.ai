-- Why a pending session waits: the last reason the worker found, one row per session. A session
-- that leaves pending has no row. It changes no row of another table.

-- +goose Up

CREATE TABLE public.session_wait_reasons (
    session_id uuid NOT NULL,
    kind character varying(32) NOT NULL,
    message text NOT NULL,
    -- The dependency that holds the session, for the kinds of a dependency.
    depends_on uuid,
    -- The scope of the resource policy, for the kinds of a limit.
    limit_scope character varying(16),
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_session_wait_reasons PRIMARY KEY (session_id),
    CONSTRAINT fk_session_wait_reasons_session_id_sessions FOREIGN KEY (session_id)
        REFERENCES public.sessions (id) ON DELETE CASCADE,
    CONSTRAINT fk_session_wait_reasons_depends_on_sessions FOREIGN KEY (depends_on)
        REFERENCES public.sessions (id) ON DELETE SET NULL,
    CONSTRAINT ck_session_wait_reasons_kind
        CHECK (kind IN ('dependency', 'dependency_failed', 'start_time', 'session_limit', 'resource_limit', 'no_agent')),
    CONSTRAINT ck_session_wait_reasons_limit_scope CHECK (limit_scope IN ('user', 'project', 'domain'))
);

CREATE INDEX ix_session_wait_reasons_depends_on ON public.session_wait_reasons USING btree (depends_on);
