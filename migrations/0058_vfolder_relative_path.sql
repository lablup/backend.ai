-- The path of the folder of a vfolder, relative to the root of its storage volume. The Storage Proxy
-- decides it and reports it with the succeeded state of a create or clone operation; the worker
-- records it and the kernel mounts read it. A vfolder that has no folder yet has none.

-- +goose Up

ALTER TABLE public.vfolders
    ADD COLUMN relative_path character varying(4096),
    ADD CONSTRAINT ck_vfolders_relative_path CHECK (relative_path IS NULL OR relative_path <> '');
