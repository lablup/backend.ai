-- BEP-1104: the model folder of a deployment revision is one of its mounts. It writes that mount
-- for each revision that names a model folder in model_vfolder_id, which main made, with the
-- destination, the permission and the subpath of the columns. The columns stay.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    added bigint;
BEGIN
    -- The mounts of a revision are read in the order of their ids, and the model folder comes
    -- first: the id is the one of the revision with the time of a UUIDv7 set to zero.
    INSERT INTO public.deployment_revision_mounts (id, deployment_revision_id, vfolder_id, mount_destination, mount_permission, subpath)
    SELECT pg_catalog.overlay(v.id::text, '00000000-0000', 1, 13)::uuid,
        v.id, v.model_vfolder_id, v.model_mount_destination, v.model_mount_permission, v.model_mount_subpath
    FROM public.deployment_revisions v
    WHERE v.model_vfolder_id IS NOT NULL
        AND NOT EXISTS (
            SELECT 1 FROM public.deployment_revision_mounts m
            WHERE m.deployment_revision_id = v.id AND m.vfolder_id = v.model_vfolder_id
                AND m.mount_destination = v.model_mount_destination);
    GET DIAGNOSTICS added = ROW_COUNT;
    RAISE NOTICE 'added the model folder mount of % deployment revisions', added;
END
$$;
-- +goose StatementEnd
