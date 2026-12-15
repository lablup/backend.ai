-- The keys of the object storages, the token of the Hugging Face registries and the keys of the
-- Reservoir registries become `credentials` rows, which `artifact_storages.credential_id` and
-- `artifact_registries.credential_id` refer to. The three tables that held them go.
--
-- A credential is a global entity: its node, the self own and govern rows and the global scope
-- owning and governing it, as for the credentials of the container registries. The secret is the
-- JSON object text of the legacy form, which the re-encryption of the secrets converts. A Reservoir registry
-- with only one of its two keys gets no credential and is named in a notice, which does not
-- hold a value.

-- +goose Up

CREATE TEMPORARY TABLE storage_credential_map ON COMMIT DROP AS
SELECT 'object_storage'::text AS kind, id AS owner_id, id AS credential_id FROM public.object_storages WHERE false;

-- The object storages with the same pair of keys share a credential.
CREATE TEMPORARY TABLE storage_key_credentials ON COMMIT DROP AS
SELECT access_key, secret_key, public.uuid_generate_v7() AS credential_id, min(id::text)::uuid AS first_storage
FROM public.object_storages
WHERE access_key <> '' AND secret_key <> ''
GROUP BY access_key, secret_key;

INSERT INTO storage_credential_map (kind, owner_id, credential_id)
SELECT 'object_storage', o.id, k.credential_id
FROM public.object_storages o
JOIN storage_key_credentials k ON k.access_key = o.access_key AND k.secret_key = o.secret_key;

INSERT INTO storage_credential_map (kind, owner_id, credential_id)
SELECT 'huggingface', id, public.uuid_generate_v7()
FROM public.huggingface_registries
WHERE COALESCE(token, '') <> ''
UNION ALL
SELECT 'reservoir', id, public.uuid_generate_v7()
FROM public.reservoir_registries
WHERE access_key <> '' AND secret_key <> '';

-- +goose StatementBegin
DO $$
DECLARE
    r record;
BEGIN
    SELECT s.name, 'object storage' AS kind INTO r
    FROM storage_key_credentials k
    JOIN public.artifact_storages s ON s.id = k.first_storage
    WHERE octet_length(jsonb_build_object('access_key_id', k.access_key)::text) > 8192
    ORDER BY s.name
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the access key of the % % is over the 8192 bytes of the settings of a credential: shorten it and run the migration again', r.kind, r.name;
    END IF;
    SELECT a.name, 'reservoir registry' AS kind INTO r
    FROM public.reservoir_registries v
    JOIN storage_credential_map m ON m.kind = 'reservoir' AND m.owner_id = v.id
    JOIN public.artifact_registries a ON a.registry_id = v.id AND a.type = 'reservoir'
    WHERE octet_length(jsonb_build_object('access_key', v.access_key)::text) > 8192
    ORDER BY a.name
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the access key of the % % is over the 8192 bytes of the settings of a credential: shorten it and run the migration again', r.kind, r.name;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    r record;
BEGIN
    FOR r IN
        SELECT 'reservoir registry' AS kind, a.name, a.id
        FROM public.reservoir_registries v
        JOIN public.artifact_registries a ON a.registry_id = v.id AND a.type = 'reservoir'
        WHERE (v.access_key = '') <> (v.secret_key = '')
        ORDER BY 1, 2, 3
    LOOP
        RAISE NOTICE 'the % % (%) has only one of its two keys: no credential is made', r.kind, r.name, r.id;
    END LOOP;
END
$$;
-- +goose StatementEnd

INSERT INTO public.credentials (id, name, type, settings, secret)
SELECT k.credential_id, left(s.name || ' / ' || k.access_key, 255), 'aws_key',
       jsonb_build_object('access_key_id', k.access_key),
       jsonb_build_object('secret_access_key', k.secret_key)::text
FROM storage_key_credentials k
JOIN public.artifact_storages s ON s.id = k.first_storage;

INSERT INTO public.credentials (id, name, type, settings, secret)
SELECT m.credential_id, left(r.name, 255), 'token', '{}'::jsonb, jsonb_build_object('token', h.token)::text
FROM storage_credential_map m
JOIN public.huggingface_registries h ON h.id = m.owner_id
JOIN public.artifact_registries r ON r.registry_id = h.id AND r.type = 'huggingface'
WHERE m.kind = 'huggingface';

INSERT INTO public.credentials (id, name, type, settings, secret)
SELECT m.credential_id, left(r.name, 255), 'keypair', jsonb_build_object('access_key', v.access_key),
       jsonb_build_object('secret_key', v.secret_key)::text
FROM storage_credential_map m
JOIN public.reservoir_registries v ON v.id = m.owner_id
JOIN public.artifact_registries r ON r.registry_id = v.id AND r.type = 'reservoir'
WHERE m.kind = 'reservoir';

UPDATE public.artifact_storages s SET credential_id = m.credential_id
FROM storage_credential_map m
WHERE m.kind = 'object_storage' AND m.owner_id = s.id;

UPDATE public.artifact_registries r SET credential_id = m.credential_id
FROM storage_credential_map m
WHERE m.kind IN ('huggingface', 'reservoir') AND r.type = m.kind AND m.owner_id = r.registry_id;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'credential', c.id FROM public.credentials c
WHERE c.id IN (SELECT credential_id FROM storage_credential_map)
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT n.id, n.id, false
FROM public.virtual_entities n
WHERE n.entity_type = 'credential' AND n.entity_id IN (SELECT credential_id FROM storage_credential_map)
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT n.id, n.id, NULL
FROM public.virtual_entities n
WHERE n.entity_type = 'credential' AND n.entity_id IN (SELECT credential_id FROM storage_credential_map)
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, n.id, false
FROM public.virtual_entities n
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name = 'global'
) g
WHERE n.entity_type = 'credential' AND n.entity_id IN (SELECT credential_id FROM storage_credential_map)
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
WHERE n.entity_type = 'credential' AND n.entity_id IN (SELECT credential_id FROM storage_credential_map)
ON CONFLICT DO NOTHING;

ALTER TABLE public.artifact_storages
    ADD CONSTRAINT fk_artifact_storages_credential_id_credentials FOREIGN KEY (credential_id) REFERENCES public.credentials(id) ON DELETE RESTRICT;
ALTER TABLE public.artifact_registries
    ADD CONSTRAINT fk_artifact_registries_credential_id_credentials FOREIGN KEY (credential_id) REFERENCES public.credentials(id) ON DELETE RESTRICT,
    DROP COLUMN registry_id;

DROP TABLE public.object_storages;
DROP TABLE public.huggingface_registries;
DROP TABLE public.reservoir_registries;
