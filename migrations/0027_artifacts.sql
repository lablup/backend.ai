-- The artifact registries, their scans, the artifacts and the artifact revisions. The tokens and
-- the keys of the Hugging Face and Reservoir registries go to `credentials` in the migration of the
-- registry and policy areas: `artifact_registries.registry_id`, `huggingface_registries.token` and
-- `reservoir_registries.access_key` and `secret_key` stay until then, and `credential_id` has no
-- foreign key yet. A revision that was being imported becomes failed: the work cannot be taken
-- over. Apply it with the manager and the worker stopped.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(format('%s: %s', name, type), '; ' ORDER BY name)
    INTO bad
    FROM public.artifact_registries
    WHERE type NOT IN ('huggingface', 'reservoir');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an artifact registry of a type that is neither huggingface nor reservoir: %', bad;
    END IF;

    SELECT string_agg(format('%s: %s %s', r.name, r.type, r.registry_id), '; ' ORDER BY r.name)
    INTO bad
    FROM public.artifact_registries r
    WHERE (r.type = 'huggingface' AND NOT EXISTS (SELECT 1 FROM public.huggingface_registries h WHERE h.id = r.registry_id))
       OR (r.type = 'reservoir' AND NOT EXISTS (SELECT 1 FROM public.reservoir_registries v WHERE v.id = r.registry_id));
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an artifact registry whose registry row does not exist: %', bad;
    END IF;

    SELECT string_agg(format('%s %s', s.kind, s.id), '; ' ORDER BY s.kind, s.id)
    INTO bad
    FROM (
        SELECT 'huggingface' AS kind, h.id FROM public.huggingface_registries h
        WHERE NOT EXISTS (SELECT 1 FROM public.artifact_registries r WHERE r.type = 'huggingface' AND r.registry_id = h.id)
        UNION ALL
        SELECT 'reservoir', v.id FROM public.reservoir_registries v
        WHERE NOT EXISTS (SELECT 1 FROM public.artifact_registries r WHERE r.type = 'reservoir' AND r.registry_id = v.id)
    ) s;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a registry row that no artifact registry points at: %', bad;
    END IF;

    SELECT string_agg(format('%s: name %s, url %s characters', r.name, length(r.name), length(u.url)), '; ' ORDER BY r.name)
    INTO bad
    FROM public.artifact_registries r
    JOIN (
        SELECT 'huggingface' AS type, id, url FROM public.huggingface_registries
        UNION ALL
        SELECT 'reservoir', id, endpoint FROM public.reservoir_registries
    ) u ON u.type = r.type AND u.id = r.registry_id
    WHERE length(r.name) > 255 OR length(u.url) > 512;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an artifact registry whose name is longer than 255 or whose url is longer than 512 characters: %', bad;
    END IF;

    SELECT string_agg(format('%s %s: registry %s (%s)', a.id, a.name, a.registry_id, a.registry_type), '; ' ORDER BY a.id)
    INTO bad
    FROM public.artifacts a
    WHERE NOT EXISTS (SELECT 1 FROM public.artifact_registries r WHERE r.registry_id = a.registry_id AND r.type = a.registry_type);
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an artifact whose registry_id no artifact registry replaces: %', bad;
    END IF;

    SELECT string_agg(format('registry %s, name %s (%s artifacts)', registry_id, name, n), '; ' ORDER BY registry_id, name)
    INTO bad
    FROM (
        SELECT registry_id, name, count(*) AS n FROM public.artifacts GROUP BY registry_id, name HAVING count(*) > 1
    ) d;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'artifacts of the same registry and name: %', bad;
    END IF;

    SELECT string_agg(format('%s %s: %s', id, name, availability), '; ' ORDER BY id)
    INTO bad
    FROM public.artifacts
    WHERE availability NOT IN ('ALIVE', 'DELETED');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an artifact whose availability is neither ALIVE nor DELETED: %', bad;
    END IF;

    -- A Reservoir revision that main stored with the id of the artifact at the remote has no artifact
    -- here. Delete such revisions (the files of an AVAILABLE one stay in the storage) and scan the
    -- registry again.
    SELECT string_agg(format('%s: artifact %s, version %s, digest %s, status %s', id, artifact_id, version, COALESCE(digest, '-'), status), '; ' ORDER BY id)
    INTO bad
    FROM public.artifact_revisions r
    WHERE NOT EXISTS (SELECT 1 FROM public.artifacts a WHERE a.id = r.artifact_id);
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an artifact revision whose artifact does not exist (% revisions, the stored files of an AVAILABLE one stay; delete the revisions and scan the registry again): %',
            (SELECT count(*) FROM public.artifact_revisions r WHERE NOT EXISTS (SELECT 1 FROM public.artifacts a WHERE a.id = r.artifact_id)), bad;
    END IF;

    SELECT string_agg(format('%s: %s / %s', id, status, remote_status), '; ' ORDER BY id)
    INTO bad
    FROM public.artifact_revisions
    WHERE status NOT IN ('SCANNED', 'PULLING', 'PULLED', 'VERIFYING', 'NEEDS_APPROVAL', 'AVAILABLE', 'FAILED', 'REJECTED')
       OR (remote_status IS NOT NULL AND remote_status NOT IN ('SCANNED', 'AVAILABLE', 'FAILED'));
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'an artifact revision with a status or a remote_status of no counterpart: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

-- artifact registries
ALTER TABLE public.artifact_registries
    ALTER COLUMN name TYPE character varying(255),
    ALTER COLUMN type TYPE character varying(64),
    ALTER COLUMN registry_id DROP NOT NULL,
    ADD COLUMN url character varying(512),
    ADD COLUMN settings jsonb DEFAULT '{}' NOT NULL,
    ADD COLUMN credential_id uuid,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL;

UPDATE public.artifact_registries r
SET url = h.url
FROM public.huggingface_registries h
WHERE r.type = 'huggingface' AND h.id = r.registry_id;

UPDATE public.artifact_registries r
SET url = v.endpoint, settings = jsonb_build_object('api_version', v.api_version)
FROM public.reservoir_registries v
WHERE r.type = 'reservoir' AND v.id = r.registry_id;

ALTER TABLE public.artifact_registries
    ALTER COLUMN url SET NOT NULL,
    ADD CONSTRAINT ck_artifact_registries_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    ADD CONSTRAINT ck_artifact_registries_settings_size CHECK (octet_length(settings::text) <= 8192);

CREATE INDEX ix_artifact_registries_type ON public.artifact_registries USING btree (type);
CREATE INDEX ix_artifact_registries_credential_id ON public.artifact_registries USING btree (credential_id);
CREATE INDEX ix_artifact_registries_settings ON public.artifact_registries USING gin (settings jsonb_path_ops);
CREATE INDEX ix_artifact_registries_created_at ON public.artifact_registries USING btree (created_at, id);
CREATE INDEX ix_artifact_registries_updated_at ON public.artifact_registries USING btree (updated_at, id);

-- The graph node of a registry is keyed by the id of the registry row of its kind in main. It is
-- the id of the artifact registry from now on: the node, its edges, the shares and the roles
-- that name it move to the new id.
CREATE TEMPORARY TABLE pg_temp.registry_node_rename (old_id uuid NOT NULL, new_id uuid NOT NULL);

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'artifact_registry', r.id
FROM public.artifact_registries r
JOIN public.virtual_entities o ON o.entity_type = 'artifact_registry' AND o.entity_id = r.registry_id
WHERE r.id <> r.registry_id
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO pg_temp.registry_node_rename (old_id, new_id)
SELECT o.id, n.id
FROM public.artifact_registries r
JOIN public.virtual_entities o ON o.entity_type = 'artifact_registry' AND o.entity_id = r.registry_id
JOIN public.virtual_entities n ON n.entity_type = 'artifact_registry' AND n.entity_id = r.id
WHERE r.id <> r.registry_id;

UPDATE public.entity_memberships m SET virtual_entity_id = r.new_id FROM pg_temp.registry_node_rename r WHERE m.virtual_entity_id = r.old_id;
UPDATE public.entity_memberships m SET member_entity_id = r.new_id FROM pg_temp.registry_node_rename r WHERE m.member_entity_id = r.old_id;
UPDATE public.scope_bindings s SET virtual_entity_id = r.new_id FROM pg_temp.registry_node_rename r WHERE s.virtual_entity_id = r.old_id;
UPDATE public.scope_bindings s SET scope_entity_id = r.new_id FROM pg_temp.registry_node_rename r WHERE s.scope_entity_id = r.old_id;

CREATE TEMPORARY TABLE pg_temp.registry_id_rename (old_id uuid NOT NULL, new_id uuid NOT NULL);
INSERT INTO pg_temp.registry_id_rename (old_id, new_id)
SELECT registry_id, id FROM public.artifact_registries WHERE id <> registry_id;

UPDATE public.entity_shares e SET target_entity_id = r.new_id
FROM pg_temp.registry_id_rename r WHERE e.target_entity_type = 'artifact_registry' AND e.target_entity_id = r.old_id;
UPDATE public.entity_shares e SET recipient_entity_id = r.new_id
FROM pg_temp.registry_id_rename r WHERE e.recipient_entity_type = 'artifact_registry' AND e.recipient_entity_id = r.old_id;
UPDATE public.roles o SET scope_id = r.new_id
FROM pg_temp.registry_id_rename r WHERE o.scope_type = 'artifact_registry' AND o.scope_id = r.old_id;

DELETE FROM public.virtual_entities n USING pg_temp.registry_node_rename r WHERE n.id = r.old_id;

UPDATE public.entity_labels l SET entity_id = r.new_id
FROM pg_temp.registry_id_rename r WHERE l.entity_type = 'artifact_registry' AND l.entity_id = r.old_id;
UPDATE public.entity_fields f SET entity_id = r.new_id::text
FROM pg_temp.registry_id_rename r WHERE f.entity_type = 'artifact_registry' AND f.entity_id = r.old_id::text;

DROP TABLE pg_temp.registry_node_rename;
DROP TABLE pg_temp.registry_id_rename;

-- Only the secrets stay in the registry rows: the next area's migration moves them to credentials.
ALTER TABLE public.huggingface_registries DROP COLUMN url;
ALTER TABLE public.reservoir_registries
    DROP COLUMN endpoint,
    DROP COLUMN api_version;

-- scan requests of a registry: a field of the registry with a lifecycle.
CREATE TABLE public.artifact_registry_scans (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    artifact_registry_id uuid NOT NULL,
    options jsonb NOT NULL,
    desired_state character varying(16),
    state character varying(16) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_artifact_registry_scans PRIMARY KEY (id),
    CONSTRAINT fk_artifact_registry_scans_artifact_registry_id FOREIGN KEY (artifact_registry_id) REFERENCES public.artifact_registries(id) ON DELETE CASCADE,
    CONSTRAINT ck_artifact_registry_scans_desired_state CHECK (desired_state = 'succeeded'),
    CONSTRAINT ck_artifact_registry_scans_state CHECK (state IN ('pending', 'running', 'succeeded', 'failed'))
);

CREATE INDEX ix_artifact_registry_scans_registry ON public.artifact_registry_scans USING btree (artifact_registry_id, created_at DESC, id);
CREATE INDEX ix_artifact_registry_scans_desired_state ON public.artifact_registry_scans USING btree (id) WHERE (desired_state IS NOT NULL);
CREATE UNIQUE INDEX uq_artifact_registry_scans_active ON public.artifact_registry_scans USING btree (artifact_registry_id) WHERE (state IN ('pending', 'running'));

-- artifacts
UPDATE public.artifacts a
SET registry_id = r.id
FROM public.artifact_registries r
WHERE r.registry_id = a.registry_id AND r.type = a.registry_type;

-- A Hugging Face artifact has no remote registry.
ALTER TABLE public.artifacts
    ALTER COLUMN source_registry_id DROP NOT NULL,
    ALTER COLUMN source_registry_type DROP NOT NULL,
    ALTER COLUMN source_registry_type TYPE character varying(64);

UPDATE public.artifacts a
SET source_registry_id = NULL, source_registry_type = NULL
FROM public.artifact_registries r
WHERE r.id = a.registry_id AND r.type = 'huggingface';

ALTER TABLE public.artifacts
    ALTER COLUMN type TYPE character varying(16) USING lower(type::text),
    ALTER COLUMN description TYPE text,
    ALTER COLUMN extra TYPE jsonb USING extra::jsonb,
    ALTER COLUMN availability DROP DEFAULT,
    ALTER COLUMN availability TYPE character varying(16),
    ADD COLUMN deleted_at timestamp with time zone,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL;

UPDATE public.artifacts
SET availability = CASE availability WHEN 'ALIVE' THEN 'ready' ELSE 'deleted' END,
    deleted_at = CASE availability WHEN 'ALIVE' THEN NULL ELSE now() END,
    created_at = LEAST(scanned_at, updated_at);

ALTER TABLE public.artifacts RENAME COLUMN availability TO state;
ALTER TABLE public.artifacts DROP COLUMN registry_type;

DROP INDEX IF EXISTS public.ix_artifacts_availability;
DROP INDEX IF EXISTS public.ix_artifacts_registry_id;
DROP INDEX IF EXISTS public.ix_artifacts_source_registry_id;
DROP INDEX IF EXISTS public.ix_artifacts_source_registry_type;

ALTER TABLE public.artifacts
    ADD CONSTRAINT fk_artifacts_registry_id_artifact_registries FOREIGN KEY (registry_id) REFERENCES public.artifact_registries(id) ON DELETE RESTRICT,
    ADD CONSTRAINT uq_artifacts_registry_id_name UNIQUE (registry_id, name),
    ADD CONSTRAINT ck_artifacts_type CHECK (type IN ('model', 'package', 'image')),
    ADD CONSTRAINT ck_artifacts_state CHECK (state IN ('ready', 'deleted')),
    ADD CONSTRAINT ck_artifacts_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL));

CREATE INDEX ix_artifacts_created_at ON public.artifacts USING btree (created_at, id);
CREATE INDEX ix_artifacts_updated_at ON public.artifacts USING btree (updated_at, id);
CREATE INDEX ix_artifacts_scanned_at ON public.artifacts USING btree (scanned_at, id);

-- artifact revisions
ALTER TABLE public.artifact_revisions RENAME COLUMN size TO size_bytes;
ALTER TABLE public.artifact_revisions RENAME COLUMN status TO state;
ALTER TABLE public.artifact_revisions RENAME COLUMN remote_status TO remote_state;
ALTER TABLE public.artifact_revisions RENAME COLUMN created_at TO source_created_at;
ALTER TABLE public.artifact_revisions RENAME COLUMN updated_at TO source_updated_at;

ALTER TABLE public.artifact_revisions
    ALTER COLUMN state TYPE character varying(16),
    ALTER COLUMN remote_state TYPE character varying(16),
    ALTER COLUMN verification_result TYPE jsonb USING verification_result::jsonb,
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN remote_revision_id uuid,
    ADD COLUMN import_id uuid,
    ADD COLUMN target_vfolder_id uuid,
    ADD COLUMN storage_prefix character varying,
    ADD COLUMN storage_namespace_id uuid,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL;

-- An import in progress cannot be taken over, so it is failed and asked again. The times of the
-- row are the scan time of the artifact; the id of a revision of a Reservoir artifact is the id
-- of the revision at the remote; the namespace is the one the association named.
UPDATE public.artifact_revisions r
SET state = CASE r.state
        WHEN 'SCANNED' THEN 'scanned'
        WHEN 'NEEDS_APPROVAL' THEN 'needs_approval'
        WHEN 'AVAILABLE' THEN 'available'
        WHEN 'REJECTED' THEN 'rejected'
        ELSE 'failed'
    END,
    remote_state = lower(r.remote_state),
    created_at = a.scanned_at,
    updated_at = a.scanned_at,
    remote_revision_id = CASE WHEN g.type = 'reservoir' THEN r.id END,
    storage_namespace_id = (
        SELECT s.storage_namespace_id FROM public.association_artifacts_storages s
        WHERE s.artifact_revision_id = r.id ORDER BY s.id LIMIT 1)
FROM public.artifacts a
JOIN public.artifact_registries g ON g.id = a.registry_id
WHERE a.id = r.artifact_id;

DROP TABLE public.association_artifacts_storages;

DROP INDEX IF EXISTS public.ix_artifact_revisions_artifact_id;
DROP INDEX IF EXISTS public.ix_artifact_revisions_created_at;
DROP INDEX IF EXISTS public.ix_artifact_revisions_updated_at;
DROP INDEX IF EXISTS public.ix_artifact_revisions_remote_status;
DROP INDEX IF EXISTS public.ix_artifact_revisions_status;
ALTER TABLE public.artifact_revisions DROP CONSTRAINT IF EXISTS uq_artifact_id_version;

ALTER TABLE public.artifact_revisions
    ADD CONSTRAINT fk_artifact_revisions_artifact_id_artifacts FOREIGN KEY (artifact_id) REFERENCES public.artifacts(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_artifact_revisions_target_vfolder_id_vfolders FOREIGN KEY (target_vfolder_id) REFERENCES public.vfolders(id) ON DELETE SET NULL,
    ADD CONSTRAINT fk_artifact_revisions_storage_namespace_id_storage_namespaces FOREIGN KEY (storage_namespace_id) REFERENCES public.storage_namespaces(id) ON DELETE RESTRICT,
    ADD CONSTRAINT uq_artifact_revisions_artifact_id_version UNIQUE (artifact_id, version),
    ADD CONSTRAINT ck_artifact_revisions_state CHECK (state IN ('scanned', 'pulling', 'verifying', 'needs_approval', 'available', 'failed', 'rejected', 'cleaning')),
    ADD CONSTRAINT ck_artifact_revisions_desired_state CHECK (desired_state IN ('available', 'scanned')),
    ADD CONSTRAINT ck_artifact_revisions_remote_state CHECK (remote_state IN ('scanned', 'available', 'failed')),
    ADD CONSTRAINT ck_artifact_revisions_import_id CHECK (desired_state <> 'available' OR import_id IS NOT NULL);

CREATE INDEX ix_artifact_revisions_state ON public.artifact_revisions USING btree (state);
CREATE INDEX ix_artifact_revisions_storage_namespace_id ON public.artifact_revisions USING btree (storage_namespace_id);
CREATE INDEX ix_artifact_revisions_target_vfolder_id ON public.artifact_revisions USING btree (target_vfolder_id);
CREATE INDEX ix_artifact_revisions_created_at ON public.artifact_revisions USING btree (created_at, id);
CREATE INDEX ix_artifact_revisions_updated_at ON public.artifact_revisions USING btree (updated_at, id);
CREATE INDEX ix_artifact_revisions_desired_state ON public.artifact_revisions USING btree (id) WHERE (desired_state IS NOT NULL);

DROP TYPE public.artifacttype;
