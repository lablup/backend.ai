-- The object storages and the VFS storages become the rows of one table, `artifact_storages`
-- (BEP-1096: the kind is the entity extension in `type`). The ids stay. The access key and the
-- secret key of an object storage go to `credentials` in the migration of the registry and policy
-- areas: the two columns stay in `object_storages` until then, and `credential_id` has no foreign
-- key yet. Apply it with the manager and the worker stopped.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(format('%s (%s)', s.name, s.source), '; ' ORDER BY s.name)
    INTO bad
    FROM (
        SELECT name, 'object_storages' AS source FROM public.object_storages
        UNION ALL
        SELECT name, 'vfs_storages' FROM public.vfs_storages
    ) s
    WHERE length(s.name) > 256;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a storage name longer than 256 characters: %', bad;
    END IF;

    SELECT string_agg(o.name, '; ' ORDER BY o.name)
    INTO bad
    FROM public.object_storages o
    JOIN public.vfs_storages v ON v.name = o.name;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an object storage and a VFS storage of the same name: %', bad;
    END IF;

    SELECT string_agg(format('%s: %s', name, endpoint), '; ' ORDER BY name)
    INTO bad
    FROM public.object_storages
    WHERE endpoint !~* '^https?://[^/[:space:]]+';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an object storage endpoint that is not an http or https URL: %', bad;
    END IF;

    SELECT string_agg(name, '; ' ORDER BY name)
    INTO bad
    FROM public.object_storages
    WHERE (access_key = '') <> (secret_key = '');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an object storage with only one of the access key and the secret key: %', bad;
    END IF;

    SELECT string_agg(name, '; ' ORDER BY name)
    INTO bad
    FROM public.object_storages
    WHERE length(access_key) > 128 OR length(secret_key) > 1024;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an object storage with an access key longer than 128 or a secret key longer than 1024 characters: %', bad;
    END IF;

    SELECT string_agg(format('%s: %s', name, base_path), '; ' ORDER BY name)
    INTO bad
    FROM public.vfs_storages
    WHERE base_path NOT LIKE '/%';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a VFS storage base_path that is not an absolute path: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

CREATE TABLE public.artifact_storages (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(256) NOT NULL,
    type character varying(64) NOT NULL,
    settings jsonb DEFAULT '{}' NOT NULL,
    storage_proxy_name character varying(256) NOT NULL,
    credential_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_artifact_storages PRIMARY KEY (id),
    CONSTRAINT uq_artifact_storages_name UNIQUE (name),
    CONSTRAINT ck_artifact_storages_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT ck_artifact_storages_settings_size CHECK (octet_length(settings::text) <= 8192)
);

CREATE INDEX ix_artifact_storages_type ON public.artifact_storages USING btree (type);
CREATE INDEX ix_artifact_storages_settings ON public.artifact_storages USING gin (settings jsonb_path_ops);
CREATE INDEX ix_artifact_storages_storage_proxy_name ON public.artifact_storages USING btree (storage_proxy_name);
CREATE INDEX ix_artifact_storages_credential_id ON public.artifact_storages USING btree (credential_id);
CREATE INDEX ix_artifact_storages_created_at ON public.artifact_storages USING btree (created_at, id);
CREATE INDEX ix_artifact_storages_updated_at ON public.artifact_storages USING btree (updated_at, id);

INSERT INTO public.artifact_storages (id, name, type, settings, storage_proxy_name)
SELECT o.id, o.name, 'object_storage',
       jsonb_build_object('endpoint', o.endpoint)
           || CASE WHEN o.region IS NULL OR o.region = '' THEN '{}'::jsonb ELSE jsonb_build_object('region', o.region) END,
       o.host
FROM public.object_storages o;

INSERT INTO public.artifact_storages (id, name, type, settings, storage_proxy_name)
SELECT v.id, v.name, 'vfs_storage', jsonb_build_object('base_path', v.base_path), v.host
FROM public.vfs_storages v;

-- Only the two keys stay: they go to credentials with the next area's migration.
ALTER TABLE public.object_storages
    DROP COLUMN name,
    DROP COLUMN host,
    DROP COLUMN endpoint,
    DROP COLUMN region;

DROP TABLE public.vfs_storages;

-- The entity type `object_storage` and `vfs_storage` of the permission graph is `artifact_storage`.
-- A node cannot change its entity_type while a share or a role points at it, so the nodes of the new
-- type take over the edges and the references, then the old nodes go.
CREATE TEMPORARY TABLE pg_temp.storage_node_rename (old_id uuid NOT NULL, new_id uuid NOT NULL);

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'artifact_storage', o.entity_id
FROM public.virtual_entities o
WHERE o.entity_type IN ('object_storage', 'vfs_storage')
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO pg_temp.storage_node_rename (old_id, new_id)
SELECT o.id, n.id
FROM public.virtual_entities o
JOIN public.virtual_entities n ON n.entity_type = 'artifact_storage' AND n.entity_id = o.entity_id
WHERE o.entity_type IN ('object_storage', 'vfs_storage');

UPDATE public.entity_memberships m SET virtual_entity_id = r.new_id FROM pg_temp.storage_node_rename r WHERE m.virtual_entity_id = r.old_id;
UPDATE public.entity_memberships m SET member_entity_id = r.new_id FROM pg_temp.storage_node_rename r WHERE m.member_entity_id = r.old_id;
UPDATE public.scope_bindings s SET virtual_entity_id = r.new_id FROM pg_temp.storage_node_rename r WHERE s.virtual_entity_id = r.old_id;
UPDATE public.scope_bindings s SET scope_entity_id = r.new_id FROM pg_temp.storage_node_rename r WHERE s.scope_entity_id = r.old_id;

UPDATE public.entity_shares SET target_entity_type = 'artifact_storage' WHERE target_entity_type IN ('object_storage', 'vfs_storage');
UPDATE public.entity_shares SET recipient_entity_type = 'artifact_storage' WHERE recipient_entity_type IN ('object_storage', 'vfs_storage');
UPDATE public.roles SET scope_type = 'artifact_storage' WHERE scope_type IN ('object_storage', 'vfs_storage');

DELETE FROM public.virtual_entities WHERE entity_type IN ('object_storage', 'vfs_storage');

UPDATE public.entity_labels SET entity_type = 'artifact_storage' WHERE entity_type IN ('object_storage', 'vfs_storage');
UPDATE public.entity_fields SET entity_type = 'artifact_storage' WHERE entity_type IN ('object_storage', 'vfs_storage');

-- A role that held both types holds the one type once: the permission of the wider field scope stays.
CREATE TEMPORARY TABLE pg_temp.storage_permission_merge (keep_id uuid NOT NULL, drop_id uuid NOT NULL);

INSERT INTO pg_temp.storage_permission_merge (keep_id, drop_id)
SELECT k.id, p.id
FROM (
    SELECT DISTINCT ON (role_id, permission) id, role_id, permission
    FROM public.permissions
    WHERE entity_type IN ('object_storage', 'vfs_storage')
    ORDER BY role_id, permission, all_fields DESC, id
) k
JOIN public.permissions p
    ON p.role_id = k.role_id AND p.permission = k.permission
    AND p.entity_type IN ('object_storage', 'vfs_storage') AND p.id <> k.id;

INSERT INTO public.permission_fields (permission_id, path)
SELECT m.keep_id, f.path
FROM pg_temp.storage_permission_merge m
JOIN public.permission_fields f ON f.permission_id = m.drop_id
JOIN public.permissions k ON k.id = m.keep_id AND NOT k.all_fields
ON CONFLICT (permission_id, path) DO NOTHING;

DELETE FROM public.permissions WHERE id IN (SELECT drop_id FROM pg_temp.storage_permission_merge);
UPDATE public.permissions SET entity_type = 'artifact_storage' WHERE entity_type IN ('object_storage', 'vfs_storage');

DELETE FROM public.role_permission_presets p
USING public.role_permission_presets q
WHERE p.entity_type IN ('object_storage', 'vfs_storage') AND q.entity_type IN ('object_storage', 'vfs_storage')
    AND p.role_preset_id = q.role_preset_id AND p.permission = q.permission AND p.id > q.id;
UPDATE public.role_permission_presets SET entity_type = 'artifact_storage' WHERE entity_type IN ('object_storage', 'vfs_storage');

DROP TABLE pg_temp.storage_node_rename;
DROP TABLE pg_temp.storage_permission_merge;
