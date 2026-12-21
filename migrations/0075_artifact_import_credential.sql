-- The credential an import request names (BAI-2520): the Storage Proxy pulls with it instead of the
-- credential of the artifact registry. NULL uses the registry credential. Like
-- `artifact_registries.credential_id`, the foreign key refuses to purge a credential an import
-- names.

-- +goose Up

ALTER TABLE public.artifact_revisions
    ADD COLUMN IF NOT EXISTS import_credential_id uuid;

ALTER TABLE public.artifact_revisions
    DROP CONSTRAINT IF EXISTS fk_artifact_revisions_import_credential_id_credentials;

ALTER TABLE public.artifact_revisions
    ADD CONSTRAINT fk_artifact_revisions_import_credential_id_credentials FOREIGN KEY (import_credential_id) REFERENCES public.credentials(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS ix_artifact_revisions_import_credential_id ON public.artifact_revisions USING btree (import_credential_id);
