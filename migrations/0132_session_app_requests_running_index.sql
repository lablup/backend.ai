-- +goose Up
-- The read of the running requests by the worker.
CREATE INDEX ix_session_app_requests_running ON public.session_app_requests USING btree (created_at, id) WHERE status = 'running';
