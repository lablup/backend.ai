-- The credential an import request names (BAI-2520): the Storage Proxy pulls with it instead of the
-- credential of the artifact registry. NULL uses the registry credential. The id has no foreign
-- key, like `artifact_registries.credential_id`.

-- +goose Up

ALTER TABLE public.artifact_revisions
    ADD COLUMN IF NOT EXISTS import_credential_id uuid;
