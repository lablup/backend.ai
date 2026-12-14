-- The storage backend types, the storage backends and the storage volumes (BEP-1078). A volume
-- is named by its id from now on: the volume names that the `proxy:volume` strings of the vfolders
-- and of the allowed hosts refer to become `storage_volumes` rows, which the vfolder migration
-- points at. Apply it with the manager and the worker stopped.

-- +goose Up

-- The `proxy:volume` strings: a vfolder host and the keys of the allowed host maps of domains,
-- projects (groups) and keypair resource policies, with the permissions of a map key. An
-- unmanaged vfolder and a vfolder that is gone (`delete-complete`) have no volume.
CREATE TEMPORARY VIEW pg_temp.storage_host_refs AS
SELECT 'vfolders' AS source, v.id::text AS ref, v.host AS host, NULL::jsonb AS perms
FROM public.vfolders v
WHERE v.status <> 'delete-complete' AND (v.unmanaged_path IS NULL OR v.unmanaged_path = '')
UNION ALL
SELECT 'domains', d.name, e.key, e.value
FROM public.domains d, LATERAL jsonb_each(d.allowed_vfolder_hosts) AS e
WHERE jsonb_typeof(d.allowed_vfolder_hosts) = 'object'
UNION ALL
SELECT 'groups', g.name, e.key, e.value
FROM public.projects g, LATERAL jsonb_each(g.allowed_vfolder_hosts) AS e
WHERE jsonb_typeof(g.allowed_vfolder_hosts) = 'object'
UNION ALL
SELECT 'keypair_resource_policies', p.name, e.key, e.value
FROM public.keypair_resource_policies p, LATERAL jsonb_each(p.allowed_vfolder_hosts) AS e
WHERE jsonb_typeof(p.allowed_vfolder_hosts) = 'object';

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(format('%s %s: %s', source, ref, host), '; ' ORDER BY source, ref)
    INTO bad
    FROM pg_temp.storage_host_refs
    WHERE strpos(host, ':') = 0;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a host without a colon (proxy:volume): %', bad;
    END IF;

    SELECT string_agg(format('%s %s: %s', source, ref, host), '; ' ORDER BY source, ref)
    INTO bad
    FROM pg_temp.storage_host_refs
    WHERE length(substr(host, strpos(host, ':') + 1)) > 64 OR substr(host, strpos(host, ':') + 1) = '';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a volume name that is empty or longer than 64 characters: %', bad;
    END IF;

    SELECT string_agg(format('%s on the proxies %s', volume, proxies), '; ' ORDER BY volume)
    INTO bad
    FROM (
        SELECT substr(host, strpos(host, ':') + 1) AS volume,
               string_agg(DISTINCT split_part(host, ':', 1), ', ') AS proxies
        FROM pg_temp.storage_host_refs
        GROUP BY substr(host, strpos(host, ':') + 1)
        HAVING count(DISTINCT split_part(host, ':', 1)) > 1
    ) s;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a volume name on different proxies, which cannot be told to be one storage: %', bad;
    END IF;

    SELECT string_agg(format('%s %s: %s=%s', source, ref, host, perms::text), '; ' ORDER BY source, ref)
    INTO bad
    FROM pg_temp.storage_host_refs
    WHERE source <> 'vfolders' AND CASE WHEN jsonb_typeof(perms) = 'array' THEN EXISTS (
        SELECT 1 FROM jsonb_array_elements(perms) x
        WHERE jsonb_typeof(x) <> 'string' OR (x #>> '{}') NOT IN (
            'create-vfolder', 'modify-vfolder', 'delete-vfolder', 'mount-in-session',
            'upload-file', 'download-file', 'invite-others', 'set-user-specific-permission')
    ) ELSE TRUE END;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an allowed host with a value that is not a list of the 8 permissions: %', bad;
    END IF;

    SELECT string_agg(format('%s: %s', name, capabilities::text), '; ' ORDER BY name)
    INTO bad
    FROM public.storage_backend_types
    WHERE jsonb_typeof(capabilities) <> 'object'
       OR (capabilities - 'supported') <> '{}'::jsonb
       OR (capabilities ? 'supported' AND jsonb_typeof(capabilities -> 'supported') <> 'array')
       OR CASE WHEN jsonb_typeof(capabilities -> 'supported') = 'array' THEN EXISTS (
            SELECT 1 FROM jsonb_array_elements(capabilities -> 'supported') x WHERE jsonb_typeof(x) <> 'string') ELSE FALSE END;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'capabilities of a storage backend type that is not {"supported": [strings]}: %', bad;
    END IF;

    SELECT string_agg(format('%s: %s', name, usage_exposure::text), '; ' ORDER BY name)
    INTO bad
    FROM public.storage_volumes
    WHERE jsonb_typeof(usage_exposure) <> 'object'
       OR (usage_exposure - 'exposed') <> '{}'::jsonb
       OR NOT (usage_exposure ? 'exposed')
       OR jsonb_typeof(usage_exposure -> 'exposed') <> 'array'
       OR CASE WHEN jsonb_typeof(usage_exposure -> 'exposed') = 'array' THEN EXISTS (
            SELECT 1 FROM jsonb_array_elements(usage_exposure -> 'exposed') x
            WHERE jsonb_typeof(x) <> 'string' OR (x #>> '{}') NOT IN ('percentage', 'used_bytes', 'capacity_bytes')) ELSE FALSE END;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'usage_exposure of a storage volume that is not {"exposed": [percentage, used_bytes, capacity_bytes]}: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

-- storage backend types: capabilities {"supported": [...]} becomes the sorted array of the names.
ALTER TABLE public.storage_backend_types ADD COLUMN capabilities_array character varying(64)[] DEFAULT '{}' NOT NULL;

UPDATE public.storage_backend_types t
SET capabilities_array = COALESCE((
    SELECT array_agg(e ORDER BY e)
    FROM jsonb_array_elements_text(t.capabilities -> 'supported') AS e
), '{}');

ALTER TABLE public.storage_backend_types DROP COLUMN capabilities;
ALTER TABLE public.storage_backend_types RENAME COLUMN capabilities_array TO capabilities;

CREATE INDEX ix_storage_backend_types_created_at ON public.storage_backend_types USING btree (created_at, id);
CREATE INDEX ix_storage_backend_types_updated_at ON public.storage_backend_types USING btree (updated_at, id);

-- storage backends: the name is no longer unique, the id is what a service declares.
ALTER TABLE public.storage_backends DROP CONSTRAINT IF EXISTS uq_storage_backends_name;

CREATE INDEX ix_storage_backends_name ON public.storage_backends USING btree (name);
CREATE INDEX ix_storage_backends_storage_backend_type_id ON public.storage_backends USING btree (storage_backend_type_id);
CREATE INDEX ix_storage_backends_created_at ON public.storage_backends USING btree (created_at, id);
CREATE INDEX ix_storage_backends_updated_at ON public.storage_backends USING btree (updated_at, id);

-- storage volumes: the name is no longer unique, a volume no service declared has no backend,
-- and the lifecycle columns and the group are new. The foreign key of the group is the storage
-- group of the policy area; the values of storage_group_id are theirs too.
ALTER TABLE public.storage_volumes
    DROP CONSTRAINT IF EXISTS uq_storage_volumes_name,
    ALTER COLUMN storage_backend_id DROP NOT NULL,
    ADD COLUMN storage_group_id uuid,
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN deleted_at timestamp with time zone,
    ADD COLUMN usage_exposure_array character varying(32)[] DEFAULT '{percentage}' NOT NULL;

UPDATE public.storage_volumes v
SET usage_exposure_array = COALESCE((
    SELECT array_agg(e ORDER BY e)
    FROM jsonb_array_elements_text(v.usage_exposure -> 'exposed') AS e
), '{}');

ALTER TABLE public.storage_volumes DROP COLUMN usage_exposure;
ALTER TABLE public.storage_volumes RENAME COLUMN usage_exposure_array TO usage_exposure;

ALTER TABLE public.storage_volumes
    ADD CONSTRAINT ck_storage_volumes_state CHECK (state IN ('ready', 'deleted')),
    ADD CONSTRAINT ck_storage_volumes_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_storage_volumes_usage_exposure CHECK (usage_exposure <@ ARRAY['percentage', 'used_bytes', 'capacity_bytes']::character varying(32)[]);

CREATE INDEX ix_storage_volumes_name ON public.storage_volumes USING btree (name);
CREATE INDEX ix_storage_volumes_storage_backend_id ON public.storage_volumes USING btree (storage_backend_id);
CREATE INDEX ix_storage_volumes_storage_group_id ON public.storage_volumes USING btree (storage_group_id);
CREATE INDEX ix_storage_volumes_created_at ON public.storage_volumes USING btree (created_at, id);
CREATE INDEX ix_storage_volumes_updated_at ON public.storage_volumes USING btree (updated_at, id);
CREATE INDEX ix_storage_volumes_deleted_at ON public.storage_volumes USING btree (deleted_at);

-- A volume name that a host names and no service declared is a volume without a backend
-- (BEP-1078: a host that was not declared gets a row too).
INSERT INTO public.storage_volumes (name)
SELECT DISTINCT substr(r.host, strpos(r.host, ':') + 1)
FROM pg_temp.storage_host_refs r
WHERE NOT EXISTS (SELECT 1 FROM public.storage_volumes v WHERE v.name = substr(r.host, strpos(r.host, ':') + 1));

-- A volume is created in the global scope: its node owns and governs itself, and the global
-- scope owns and governs it.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'storage_volume', v.id
FROM public.storage_volumes v
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT n.id, n.id, FALSE
FROM public.virtual_entities n
WHERE n.entity_type = 'storage_volume'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT n.id, n.id, NULL
FROM public.virtual_entities n
WHERE n.entity_type = 'storage_volume'
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, n.id, FALSE
FROM public.virtual_entities n
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name = 'global'
) g
WHERE n.entity_type = 'storage_volume'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT n.id, g.id, NULL
FROM public.virtual_entities n
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name = 'global'
) g
WHERE n.entity_type = 'storage_volume'
ON CONFLICT DO NOTHING;

-- The links of a service to a backend and to a volume: the name, the check time and the anomaly
-- (BEP-1078). The status of main is the anomaly, and a link that was never checked has none.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(format('service %s, volume %s: %s', service_catalog_id, storage_volume_id, status), '; ' ORDER BY service_catalog_id, storage_volume_id)
    INTO bad
    FROM public.storage_volume_service_holdings
    WHERE status_checked_at IS NOT NULL AND lower(status) NOT IN ('none', 'detected');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a storage volume service link whose status is neither none nor detected: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.service_storage_backend_status RENAME TO service_catalog_storage_backend_relations;
ALTER TABLE public.service_catalog_storage_backend_relations RENAME CONSTRAINT pk_service_storage_backend_status TO pk_service_catalog_storage_backend_relations;
ALTER TABLE public.service_catalog_storage_backend_relations RENAME CONSTRAINT fk_service_storage_backend_status_service_catalog_id TO fk_service_catalog_storage_backend_relations_service_catalog_id;
ALTER TABLE public.service_catalog_storage_backend_relations RENAME CONSTRAINT fk_service_storage_backend_status_storage_backend_id TO fk_service_catalog_storage_backend_relations_storage_backend_id;
ALTER TABLE public.service_catalog_storage_backend_relations RENAME COLUMN status_checked_at TO checked_at;
DROP INDEX IF EXISTS public.ix_service_storage_backend_status_storage_backend_id;
CREATE INDEX ix_service_catalog_storage_backend_relations_storage_backend_id ON public.service_catalog_storage_backend_relations USING btree (storage_backend_id);

ALTER TABLE public.storage_volume_service_holdings RENAME TO service_catalog_storage_volume_relations;
ALTER TABLE public.service_catalog_storage_volume_relations RENAME CONSTRAINT pk_storage_volume_service_holdings TO pk_service_catalog_storage_volume_relations;
ALTER TABLE public.service_catalog_storage_volume_relations RENAME CONSTRAINT fk_storage_volume_service_holdings_service_catalog_id TO fk_service_catalog_storage_volume_relations_service_catalog_id;
ALTER TABLE public.service_catalog_storage_volume_relations RENAME CONSTRAINT fk_storage_volume_service_holdings_storage_volume_id TO fk_service_catalog_storage_volume_relations_storage_volume_id;
ALTER TABLE public.service_catalog_storage_volume_relations RENAME COLUMN status_checked_at TO checked_at;
ALTER TABLE public.service_catalog_storage_volume_relations RENAME COLUMN status TO anomaly;
ALTER TABLE public.service_catalog_storage_volume_relations
    ALTER COLUMN anomaly DROP NOT NULL,
    ALTER COLUMN anomaly TYPE character varying(16);
UPDATE public.service_catalog_storage_volume_relations
SET anomaly = CASE WHEN checked_at IS NULL THEN NULL ELSE lower(anomaly) END;
ALTER TABLE public.service_catalog_storage_volume_relations
    ADD CONSTRAINT ck_service_catalog_storage_volume_relations_anomaly CHECK (anomaly IN ('none', 'detected')),
    ADD CONSTRAINT ck_service_catalog_storage_volume_relations_checked CHECK ((anomaly IS NULL) = (checked_at IS NULL));
DROP INDEX IF EXISTS public.ix_storage_volume_service_holdings_storage_volume_id;
CREATE INDEX ix_service_catalog_storage_volume_relations_storage_volume_id ON public.service_catalog_storage_volume_relations USING btree (storage_volume_id);

DROP VIEW pg_temp.storage_host_refs;
