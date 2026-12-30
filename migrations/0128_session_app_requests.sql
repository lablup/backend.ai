-- +goose Up
-- session_app_requests: the requests to start and stop an app of the main kernel of a session.
-- The API server inserts a pending row and the worker passes it to the kernel.
CREATE TABLE public.session_app_requests (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    session_id uuid NOT NULL,
    kernel_id uuid NOT NULL,
    app_name text NOT NULL,
    operation character varying(8) NOT NULL,
    arguments jsonb DEFAULT '[]' NOT NULL,
    environ jsonb DEFAULT '{}' NOT NULL,
    status character varying(16) DEFAULT 'pending' NOT NULL,
    error_message text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_session_app_requests PRIMARY KEY (id),
    CONSTRAINT ck_session_app_requests_operation CHECK (operation IN ('start', 'stop')),
    CONSTRAINT ck_session_app_requests_status CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'superseded')),
    CONSTRAINT ck_session_app_requests_error_message_size CHECK (char_length(error_message) <= 4096),
    CONSTRAINT fk_session_app_requests_session_id_sessions FOREIGN KEY (session_id) REFERENCES public.sessions (id) ON DELETE CASCADE,
    CONSTRAINT fk_session_app_requests_kernel_id_kernels FOREIGN KEY (kernel_id) REFERENCES public.kernels (id) ON DELETE CASCADE
);

CREATE INDEX ix_session_app_requests_session_id ON public.session_app_requests USING btree (session_id);
CREATE INDEX ix_session_app_requests_kernel_id ON public.session_app_requests USING btree (kernel_id);
-- One pending request per app of a kernel.
CREATE UNIQUE INDEX uq_session_app_requests_pending_app ON public.session_app_requests USING btree (kernel_id, app_name) WHERE status = 'pending';
CREATE INDEX ix_session_app_requests_pending ON public.session_app_requests USING btree (created_at, id) WHERE status = 'pending';
CREATE INDEX ix_session_app_requests_finished ON public.session_app_requests USING btree (updated_at, id) WHERE status IN ('succeeded', 'failed', 'superseded');
