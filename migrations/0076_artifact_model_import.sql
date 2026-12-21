-- The import of a model a scan carries (BAI-2529). A scan that imports names the credential the
-- Storage Proxy reads with, the vfolder the files go into, and the revision it settles on. The
-- foreign key of `credential_id` refuses to purge a credential a scan still names; the worker
-- clears it when the scan settles. `target_vfolder_requested` stays true when the vfolder is
-- deleted (the foreign key sets `target_vfolder_id` to NULL), so the import fails instead of
-- going to the shared storage.

-- +goose Up

ALTER TABLE public.artifact_registry_scans
    ADD COLUMN IF NOT EXISTS credential_id uuid,
    ADD COLUMN IF NOT EXISTS import_requested boolean DEFAULT false NOT NULL,
    ADD COLUMN IF NOT EXISTS target_vfolder_requested boolean DEFAULT false NOT NULL,
    ADD COLUMN IF NOT EXISTS target_vfolder_id uuid,
    ADD COLUMN IF NOT EXISTS artifact_revision_id uuid;

ALTER TABLE public.artifact_registry_scans
    DROP CONSTRAINT IF EXISTS fk_artifact_registry_scans_credential_id_credentials,
    DROP CONSTRAINT IF EXISTS fk_artifact_registry_scans_target_vfolder_id_vfolders,
    DROP CONSTRAINT IF EXISTS fk_artifact_registry_scans_artifact_revision_id_artifact_revisions;

ALTER TABLE public.artifact_registry_scans
    ADD CONSTRAINT fk_artifact_registry_scans_credential_id_credentials FOREIGN KEY (credential_id) REFERENCES public.credentials(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_artifact_registry_scans_target_vfolder_id_vfolders FOREIGN KEY (target_vfolder_id) REFERENCES public.vfolders(id) ON DELETE SET NULL,
    ADD CONSTRAINT fk_artifact_registry_scans_artifact_revision_id_artifact_revisions FOREIGN KEY (artifact_revision_id) REFERENCES public.artifact_revisions(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS ix_artifact_registry_scans_credential_id ON public.artifact_registry_scans USING btree (credential_id) WHERE (credential_id IS NOT NULL);
CREATE INDEX IF NOT EXISTS ix_artifact_registry_scans_target_vfolder_id ON public.artifact_registry_scans USING btree (target_vfolder_id) WHERE (target_vfolder_id IS NOT NULL);
CREATE INDEX IF NOT EXISTS ix_artifact_registry_scans_artifact_revision_id ON public.artifact_registry_scans USING btree (artifact_revision_id) WHERE (artifact_revision_id IS NOT NULL);

-- An import scan is limited per (registry, model): one active import of a model, and an import
-- does not block another model, another user or a scan of the whole registry. The scans that do
-- not import stay one active scan per registry.
DROP INDEX IF EXISTS public.uq_artifact_registry_scans_active;
CREATE UNIQUE INDEX uq_artifact_registry_scans_active ON public.artifact_registry_scans USING btree (artifact_registry_id) WHERE (state IN ('pending', 'running') AND NOT import_requested);
CREATE UNIQUE INDEX IF NOT EXISTS uq_artifact_registry_scans_active_import ON public.artifact_registry_scans USING btree (artifact_registry_id, lower((options -> 'models' -> 0) ->> 'model_id')) WHERE (state IN ('pending', 'running') AND import_requested);
