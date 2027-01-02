-- +goose Up
-- What the execution environment can do, as the Manager worker records it once it has built its
-- runtime. The api reads it when it takes a request. NULL is not recorded yet.
ALTER TABLE public.execution_environments ADD COLUMN capabilities jsonb;
