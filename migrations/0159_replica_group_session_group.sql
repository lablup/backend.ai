-- A replica group whose replicas do not run as sessions has no session group. It changes no row:
-- every group that exists keeps its own.

-- +goose Up

ALTER TABLE public.replica_groups
    ALTER COLUMN session_group_id DROP NOT NULL;
