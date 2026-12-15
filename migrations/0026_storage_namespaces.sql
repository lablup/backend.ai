-- `storage_namespace` becomes `storage_namespaces`, and the storage it belongs to has a foreign key
-- (`artifact_storage_id`, the former `storage_id`: the ids of the two storage tables are the ids of
-- `artifact_storages`). The artifact migration points a revision at its namespace and drops
-- `association_artifacts_storages`.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(format('%s: storage %s', n.id, n.storage_id), '; ' ORDER BY n.id)
    INTO bad
    FROM public.storage_namespace n
    WHERE NOT EXISTS (SELECT 1 FROM public.artifact_storages s WHERE s.id = n.storage_id);
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a storage namespace of a storage that does not exist: %', bad;
    END IF;

    SELECT string_agg(format('%s: %s characters', id, length(namespace)), '; ' ORDER BY id)
    INTO bad
    FROM public.storage_namespace
    WHERE length(namespace) > 1024;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a storage namespace longer than 1024 characters: %', bad;
    END IF;

    SELECT string_agg(format('%s: revision %s, namespace %s', a.id, a.artifact_revision_id, a.storage_namespace_id), '; ' ORDER BY a.id)
    INTO bad
    FROM public.association_artifacts_storages a
    WHERE NOT EXISTS (SELECT 1 FROM public.artifact_revisions r WHERE r.id = a.artifact_revision_id)
       OR NOT EXISTS (SELECT 1 FROM public.storage_namespace n WHERE n.id = a.storage_namespace_id);
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a storage of an artifact revision that points at a revision or a namespace that does not exist: %', bad;
    END IF;

    SELECT string_agg(format('%s: %s, the storage is %s', a.id, a.storage_type, s.type), '; ' ORDER BY a.id)
    INTO bad
    FROM public.association_artifacts_storages a
    JOIN public.storage_namespace n ON n.id = a.storage_namespace_id
    JOIN public.artifact_storages s ON s.id = n.storage_id
    WHERE a.storage_type <> s.type;
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a storage of an artifact revision whose storage_type differs from the type of its storage: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

CREATE TABLE public.storage_namespaces (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    artifact_storage_id uuid NOT NULL,
    namespace character varying(1024) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_namespaces PRIMARY KEY (id),
    CONSTRAINT uq_storage_namespaces_artifact_storage_id_namespace UNIQUE (artifact_storage_id, namespace),
    CONSTRAINT fk_storage_namespaces_artifact_storage_id_artifact_storages FOREIGN KEY (artifact_storage_id) REFERENCES public.artifact_storages(id) ON DELETE RESTRICT
);

CREATE INDEX ix_storage_namespaces_namespace ON public.storage_namespaces USING btree (namespace);
CREATE INDEX ix_storage_namespaces_created_at ON public.storage_namespaces USING btree (created_at, id);
CREATE INDEX ix_storage_namespaces_updated_at ON public.storage_namespaces USING btree (updated_at, id);

INSERT INTO public.storage_namespaces (id, artifact_storage_id, namespace)
SELECT n.id, n.storage_id, n.namespace
FROM public.storage_namespace n;

DROP TABLE public.storage_namespace;
