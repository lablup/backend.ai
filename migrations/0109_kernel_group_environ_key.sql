-- +goose Up
-- The keys a kernel takes (resourceopts.EnvironNameRefusal), so a replica session keeps the
-- names a deployment accepted. NOT VALID keeps the stored rows: a key of 254 to 256 characters
-- passed the earlier check.
ALTER TABLE public.kernel_group_environ
    DROP CONSTRAINT ck_kernel_group_environ_key_is_environ_name,
    ADD CONSTRAINT ck_kernel_group_environ_key_is_environ_name CHECK (
        (key)::text ~ '^[-._a-zA-Z][-._a-zA-Z0-9]*$'
        AND length(key) <= 253
        AND key <> '.'
        AND left(key, 2) <> '..'
        AND key <> 'bootstrap.sh'
    ) NOT VALID;
