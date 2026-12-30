-- +goose Up
-- The order of a search of the requests by the time they were made.
CREATE INDEX ix_session_app_requests_created_at ON public.session_app_requests USING btree (created_at, id);
