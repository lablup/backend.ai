-- The v2 stores of the user and the project name the policy by `resource_policy_id` and do not
-- write `resource_policy`, the name column of main. The column stays for the migrations that read
-- it and a later migration drops it; it only accepts a row that has no name.

-- +goose Up

ALTER TABLE public.users ALTER COLUMN resource_policy DROP NOT NULL;
ALTER TABLE public.projects ALTER COLUMN resource_policy DROP NOT NULL;
