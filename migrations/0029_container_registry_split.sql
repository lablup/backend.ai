-- The container registry server, its namespaces and the credential (BEP-1096), with the lifecycle
-- columns, the project relation and the permission graph rows of the new entities.
--
-- A registry row of `main` is one namespace of v2 and keeps its id, so the images, the domain
-- relations and the project relations keep their values and only their columns are renamed. Rows
-- with the same `registry_name` fold into one server row (`container_registries`, a new id).
-- The login of a row (`username` and `password`, the AWS keys of `extra`) becomes a credential.
-- Every `extra` key moves or the migration fails naming it. A key of a type that does not read it
-- (the `region` of an ecr-public row, the `entity_type` of a row other than github, the
-- `api_endpoint` of a row other than gitlab) is dropped, and so are the `access_token` and
-- `secret_access_token` of the ecr template, which main does not read.

-- +goose Up

UPDATE public.container_registries SET ssl_verify = true WHERE ssl_verify IS NULL;
UPDATE public.container_registries SET project = '' WHERE project IS NULL;

ALTER TABLE public.container_registries
    ADD COLUMN settings jsonb DEFAULT '{}' NOT NULL,
    ADD COLUMN server_settings jsonb DEFAULT '{}' NOT NULL,
    ADD COLUMN webhook_secret_hash bytea;

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT r.registry_name, r.id INTO bad
    FROM public.container_registries r
    WHERE r.extra IS NOT NULL AND jsonb_typeof(r.extra::jsonb) NOT IN ('object', 'null')
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.extra of the registry % (%) is not a JSON object', bad.registry_name, bad.id;
    END IF;

    SELECT r.registry_name, r.id, e.key INTO bad
    FROM public.container_registries r
    CROSS JOIN LATERAL jsonb_each(CASE WHEN jsonb_typeof(r.extra::jsonb) = 'object' THEN r.extra::jsonb ELSE '{}'::jsonb END) AS e(key, value)
    WHERE e.value <> 'null'::jsonb
      AND e.key NOT IN ('access_key', 'secret_access_key', 'region', 'entity_type', 'api_endpoint', 'webhook_auth_header', 'access_token', 'secret_access_token')
    ORDER BY r.registry_name, r.id, e.key
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.extra of the registry % (%) has the key %, which v2 has no place for: remove the key and run the migration again',
            bad.registry_name, bad.id, bad.key;
    END IF;

    SELECT r.registry_name, r.id, e.key INTO bad
    FROM public.container_registries r
    CROSS JOIN LATERAL jsonb_each(CASE WHEN jsonb_typeof(r.extra::jsonb) = 'object' THEN r.extra::jsonb ELSE '{}'::jsonb END) AS e(key, value)
    WHERE e.value <> 'null'::jsonb AND jsonb_typeof(e.value) <> 'string'
    ORDER BY r.registry_name, r.id, e.key
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.extra.% of the registry % (%) is not a string', bad.key, bad.registry_name, bad.id;
    END IF;

    SELECT r.registry_name, r.id, r.type INTO bad
    FROM public.container_registries r
    WHERE r.type NOT IN ('docker', 'harbor', 'harbor2', 'github', 'gitlab', 'ecr', 'ecr-public', 'local', 'ocp')
    ORDER BY r.registry_name, r.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries of the registry % (%) has the unknown type %: set a type of main (docker, harbor, harbor2, github, gitlab, ecr, ecr-public, local, ocp) and run the migration again',
            bad.registry_name, bad.id, bad.type;
    END IF;

    SELECT r.registry_name, r.id INTO bad
    FROM public.container_registries r
    WHERE r.type IN ('ecr', 'ecr-public')
      AND (COALESCE(r.extra::jsonb ->> 'access_key', '') = '') <> (COALESCE(r.extra::jsonb ->> 'secret_access_key', '') = '')
    ORDER BY r.registry_name, r.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.extra of the registry % (%) has only one of access_key and secret_access_key', bad.registry_name, bad.id;
    END IF;

    SELECT r.registry_name, r.id INTO bad
    FROM public.container_registries r
    WHERE r.type NOT IN ('local', 'github', 'gitlab')
      AND COALESCE(r.password, '') <> '' AND COALESCE(r.username, '') = ''
    ORDER BY r.registry_name, r.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries of the registry % (%) has a password and no username, which v2 has no place for: set the username and run the migration again',
            bad.registry_name, bad.id;
    END IF;

    SELECT r.registry_name, r.id INTO bad
    FROM public.container_registries r
    WHERE CASE WHEN r.type IN ('ecr', 'ecr-public') THEN octet_length(jsonb_build_object('access_key_id', r.extra::jsonb ->> 'access_key')::text) ELSE 0 END > 8192
       OR CASE WHEN r.type = 'local' THEN 0 ELSE octet_length(jsonb_build_object('username', r.username)::text) END > 8192
    ORDER BY r.registry_name, r.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries of the registry % (%) has a username or an access key over the 8192 bytes of the settings of a credential: shorten it and run the migration again',
            bad.registry_name, bad.id;
    END IF;

    FOR bad IN
        SELECT r.registry_name, r.id
        FROM public.container_registries r
        WHERE r.type <> 'local'
          AND COALESCE(r.username, '') <> '' AND COALESCE(r.password, '') = ''
        ORDER BY r.registry_name, r.id
    LOOP
        RAISE NOTICE 'container_registries of the registry % (%) has a username and no password: no credential is made', bad.registry_name, bad.id;
    END LOOP;

    FOR bad IN
        SELECT r.registry_name, r.id
        FROM public.container_registries r
        WHERE r.type = 'local'
          AND (COALESCE(r.username, '') <> '' OR COALESCE(r.password, '') <> ''
               OR COALESCE(r.extra::jsonb ->> 'access_key', '') <> '' OR COALESCE(r.extra::jsonb ->> 'secret_access_key', '') <> '')
        ORDER BY r.registry_name, r.id
    LOOP
        RAISE NOTICE 'container_registries of the local registry % (%) has login values, which a local registry does not use: no credential is made', bad.registry_name, bad.id;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- The values only the type reads: the server settings, the namespace settings and the hash of
-- the webhook secret of harbor2.
UPDATE public.container_registries r
SET settings = CASE r.type
        WHEN 'github' THEN jsonb_strip_nulls(jsonb_build_object('owner_kind', r.extra::jsonb ->> 'entity_type'))
        ELSE '{}'::jsonb
    END,
    server_settings = CASE r.type
        WHEN 'gitlab' THEN jsonb_strip_nulls(jsonb_build_object('api_endpoint', r.extra::jsonb ->> 'api_endpoint'))
        WHEN 'ecr' THEN jsonb_strip_nulls(jsonb_build_object('region', NULLIF(r.extra::jsonb ->> 'region', '')))
        ELSE '{}'::jsonb
    END
WHERE r.extra IS NOT NULL;

UPDATE public.container_registries
SET webhook_secret_hash = sha256(convert_to(extra::jsonb ->> 'webhook_auth_header', 'UTF8'))
WHERE type = 'harbor2' AND COALESCE(extra::jsonb ->> 'webhook_auth_header', '') <> '';

-- v2 takes the webhooks of harbor2 only.
-- +goose StatementBegin
DO $$
DECLARE
    dropped bigint;
BEGIN
    SELECT count(*) INTO dropped
    FROM public.container_registries
    WHERE type <> 'harbor2' AND COALESCE(extra::jsonb ->> 'webhook_auth_header', '') <> '';
    IF dropped > 0 THEN
        RAISE NOTICE '0029: % registries of a type other than harbor2 have a webhook secret, which is dropped', dropped;
    END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
    dup text;
BEGIN
    SELECT string_agg(format('%s / %s', registry_name, CASE WHEN project = '' THEN '<none>' ELSE project END), ', ' ORDER BY registry_name, project)
    INTO dup
    FROM (
        SELECT registry_name, project
        FROM public.container_registries
        GROUP BY registry_name, project
        HAVING count(*) > 1
    ) d;
    IF dup IS NOT NULL THEN
        RAISE EXCEPTION 'container_registries has registries with the same registry_name and namespace: %. Change the name or the namespace of all but one and run the migration again', dup;
    END IF;

    SELECT g.registry_name, g.what, g.members INTO bad
    FROM (
        SELECT registry_name, 'url' AS what,
               string_agg(format('%s (%s)', id, url), ', ' ORDER BY id) AS members
        FROM public.container_registries GROUP BY registry_name HAVING count(DISTINCT url) > 1
        UNION ALL
        SELECT registry_name, 'type',
               string_agg(format('%s (%s)', id, type), ', ' ORDER BY id)
        FROM public.container_registries GROUP BY registry_name HAVING count(DISTINCT type) > 1
        UNION ALL
        SELECT registry_name, 'ssl_verify',
               string_agg(format('%s (%s)', id, ssl_verify), ', ' ORDER BY id)
        FROM public.container_registries GROUP BY registry_name HAVING count(DISTINCT ssl_verify) > 1
        UNION ALL
        SELECT registry_name, 'server settings (the gitlab api_endpoint, the ecr region)',
               string_agg(format('%s (%s)', id, server_settings), ', ' ORDER BY id)
        FROM public.container_registries GROUP BY registry_name HAVING count(DISTINCT server_settings) > 1
    ) g
    ORDER BY g.registry_name, g.what
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries of the registry % have different %: v2 has one server per registry_name: %. Make them equal or change the registry_name and run the migration again',
            bad.registry_name, bad.what, bad.members;
    END IF;
END
$$;
-- +goose StatementEnd

-- The row of main is the namespace row. The names the server table takes are freed first.
ALTER TABLE public.container_registries RENAME TO container_registry_namespaces;
ALTER TABLE public.container_registry_namespaces RENAME CONSTRAINT pk_container_registries TO pk_container_registry_namespaces;
ALTER INDEX public.ix_container_registries_is_global RENAME TO ix_container_registry_namespaces_is_global;
ALTER INDEX public.ix_container_registries_project RENAME TO ix_container_registry_namespaces_namespace;
DROP INDEX IF EXISTS public.ix_container_registries_registry_name;
DROP INDEX IF EXISTS public.ix_container_registries_ssl_verify;
DROP INDEX IF EXISTS public.ix_container_registries_type;
DROP INDEX IF EXISTS public.ix_container_registries_url;

ALTER TABLE public.container_registry_namespaces RENAME COLUMN project TO namespace;
ALTER TABLE public.container_registry_namespaces
    ALTER COLUMN namespace SET NOT NULL,
    ADD COLUMN registry_id uuid,
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN created_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL;

CREATE TABLE public.container_registries (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    registry_name character varying(255) NOT NULL,
    url character varying(512) NOT NULL,
    type character varying(64) NOT NULL,
    settings jsonb DEFAULT '{}' NOT NULL,
    ssl_verify boolean DEFAULT true NOT NULL,
    desired_state character varying(16),
    state character varying(16) DEFAULT 'ready' NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_container_registries PRIMARY KEY (id),
    CONSTRAINT uq_container_registries_registry_name UNIQUE (registry_name),
    CONSTRAINT ck_container_registries_desired_state CHECK (desired_state = 'purged'),
    CONSTRAINT ck_container_registries_state CHECK (state IN ('ready', 'purging')),
    CONSTRAINT ck_container_registries_purge_request CHECK (state <> 'purging' OR desired_state IS NOT NULL),
    CONSTRAINT ck_container_registries_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT ck_container_registries_settings_size CHECK (octet_length(settings::text) <= 8192)
);

CREATE INDEX ix_container_registries_type ON public.container_registries USING btree (type);
CREATE INDEX ix_container_registries_settings ON public.container_registries USING gin (settings jsonb_path_ops);
CREATE INDEX ix_container_registries_created_at ON public.container_registries USING btree (created_at, id);
CREATE INDEX ix_container_registries_updated_at ON public.container_registries USING btree (updated_at, id);
CREATE INDEX ix_container_registries_desired_state ON public.container_registries USING btree (id) WHERE desired_state IS NOT NULL;

INSERT INTO public.container_registries (registry_name, url, type, settings, ssl_verify)
SELECT registry_name, min(url), min(type), (array_agg(server_settings))[1], bool_and(ssl_verify)
FROM public.container_registry_namespaces
GROUP BY registry_name;

UPDATE public.container_registry_namespaces n
SET registry_id = s.id
FROM public.container_registries s
WHERE s.registry_name = n.registry_name;

CREATE TABLE public.credentials (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(255) NOT NULL,
    type character varying(64) NOT NULL,
    settings jsonb DEFAULT '{}' NOT NULL,
    secret text NOT NULL,
    desired_state character varying(16),
    state character varying(16) DEFAULT 'ready' NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_credentials PRIMARY KEY (id),
    CONSTRAINT ck_credentials_desired_state CHECK (desired_state = 'purged'),
    CONSTRAINT ck_credentials_state CHECK (state IN ('ready', 'purging')),
    CONSTRAINT ck_credentials_purge_request CHECK (state <> 'purging' OR desired_state IS NOT NULL),
    CONSTRAINT ck_credentials_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT ck_credentials_settings_size CHECK (octet_length(settings::text) <= 8192)
);

CREATE INDEX ix_credentials_type ON public.credentials USING btree (type);
CREATE INDEX ix_credentials_settings ON public.credentials USING gin (settings jsonb_path_ops);
CREATE INDEX ix_credentials_created_at ON public.credentials USING btree (created_at, id);
CREATE INDEX ix_credentials_updated_at ON public.credentials USING btree (updated_at, id);
CREATE INDEX ix_credentials_desired_state ON public.credentials USING btree (id) WHERE desired_state IS NOT NULL;

CREATE TABLE public.container_registry_credentials (
    credential_id uuid NOT NULL,
    registry_id uuid NOT NULL,
    CONSTRAINT pk_container_registry_credentials PRIMARY KEY (credential_id),
    CONSTRAINT fk_container_registry_credentials_credential_id FOREIGN KEY (credential_id) REFERENCES public.credentials(id) ON DELETE CASCADE,
    CONSTRAINT fk_container_registry_credentials_registry_id FOREIGN KEY (registry_id) REFERENCES public.container_registries(id) ON DELETE CASCADE
);

CREATE INDEX ix_container_registry_credentials_registry_id ON public.container_registry_credentials USING btree (registry_id);

CREATE TABLE public.container_registry_credential_namespaces (
    credential_id uuid NOT NULL,
    namespace_id uuid NOT NULL,
    CONSTRAINT pk_container_registry_credential_namespaces PRIMARY KEY (credential_id, namespace_id),
    CONSTRAINT fk_container_registry_credential_namespaces_credential_id FOREIGN KEY (credential_id) REFERENCES public.credentials(id) ON DELETE CASCADE,
    CONSTRAINT fk_container_registry_credential_namespaces_namespace_id FOREIGN KEY (namespace_id) REFERENCES public.container_registry_namespaces(id) ON DELETE CASCADE
);

CREATE INDEX ix_container_registry_credential_namespaces_namespace_id ON public.container_registry_credential_namespaces USING btree (namespace_id);

-- A credential per login: the AWS key pair of an ecr row (aws_key), and the password (a token for
-- github and gitlab, a basic login otherwise, an ecr row has both). The rows of one server with
-- the same login share one credential, which reaches the namespace of each of them. A username
-- without a password is no login, and a local registry has no credential kind.
WITH src AS MATERIALIZED (
    SELECT n.id AS namespace_id, n.registry_id, n.registry_name, 'aws_key' AS kind,
           jsonb_build_object('access_key_id', n.extra::jsonb ->> 'access_key') AS settings,
           jsonb_build_object('secret_access_key', n.extra::jsonb ->> 'secret_access_key') AS secret
    FROM public.container_registry_namespaces n
    WHERE n.type IN ('ecr', 'ecr-public') AND COALESCE(n.extra::jsonb ->> 'secret_access_key', '') <> ''
    UNION ALL
    SELECT n.id, n.registry_id, n.registry_name,
           CASE WHEN n.type IN ('github', 'gitlab') THEN 'token' ELSE 'basic' END,
           CASE
               WHEN n.type IN ('github', 'gitlab') THEN jsonb_strip_nulls(jsonb_build_object('username', NULLIF(n.username, '')))
               ELSE jsonb_build_object('username', n.username)
           END,
           CASE
               WHEN n.type IN ('github', 'gitlab') THEN jsonb_build_object('token', n.password)
               ELSE jsonb_build_object('password', n.password)
           END
    FROM public.container_registry_namespaces n
    WHERE n.type <> 'local' AND COALESCE(n.password, '') <> ''
), grp AS MATERIALIZED (
    SELECT public.uuid_generate_v7() AS credential_id, registry_id, min(registry_name) AS registry_name,
           kind, settings, secret, array_agg(namespace_id) AS namespace_ids
    FROM src
    GROUP BY registry_id, kind, settings, secret
), made AS (
    INSERT INTO public.credentials (id, name, type, settings, secret)
    SELECT credential_id,
           left(registry_name || ' / ' || COALESCE(settings ->> 'username', settings ->> 'access_key_id', kind), 255),
           kind, settings, secret::text
    FROM grp
    RETURNING id
), linked AS (
    INSERT INTO public.container_registry_credentials (credential_id, registry_id)
    SELECT credential_id, registry_id FROM grp
    RETURNING credential_id
)
INSERT INTO public.container_registry_credential_namespaces (credential_id, namespace_id)
SELECT credential_id, unnest(namespace_ids) FROM grp;

-- The images, the domain relations and the project relations keep their values: their columns
-- name the namespace now.
ALTER TABLE public.images RENAME COLUMN registry_id TO namespace_id;
ALTER INDEX public.ix_images_registry_id RENAME TO ix_images_namespace_id;
ALTER TABLE public.images
    RENAME CONSTRAINT fk_images_registry_id_container_registries TO fk_images_namespace_id_container_registry_namespaces;

ALTER TABLE public.domain_container_registry_relations RENAME COLUMN container_registry_id TO namespace_id;
ALTER INDEX public.ix_domain_container_registry_relations_container_registry_id
    RENAME TO ix_domain_container_registry_relations_namespace_id;
ALTER TABLE public.domain_container_registry_relations
    RENAME CONSTRAINT fk_domain_container_registry_relations_container_registry_id TO fk_domain_container_registry_relations_namespace_id;

-- The project relation: the row id goes and the two foreign keys are the key.
ALTER TABLE public.association_container_registries_groups RENAME TO project_container_registry_relations;
ALTER TABLE public.project_container_registry_relations DROP CONSTRAINT pk_association_container_registries_groups;
ALTER TABLE public.project_container_registry_relations DROP CONSTRAINT uq_registry_id_project_id;
ALTER TABLE public.project_container_registry_relations DROP COLUMN id;
ALTER TABLE public.project_container_registry_relations RENAME COLUMN registry_id TO namespace_id;
ALTER TABLE public.project_container_registry_relations
    ADD CONSTRAINT pk_project_container_registry_relations PRIMARY KEY (project_id, namespace_id);
ALTER TABLE public.project_container_registry_relations
    RENAME CONSTRAINT fk_association_container_registries_groups_project_id TO fk_project_container_registry_relations_project_id;
ALTER TABLE public.project_container_registry_relations
    RENAME CONSTRAINT fk_association_container_registries_groups_registry_id TO fk_project_container_registry_relations_namespace_id;
CREATE INDEX ix_project_container_registry_relations_namespace_id ON public.project_container_registry_relations USING btree (namespace_id);

-- The default registry that `projects.container_registry` names is the default of the
-- relation. The column stays for the migration of the project.
-- +goose StatementBegin
DO $$
DECLARE
    p record;
    target uuid;
BEGIN
    FOR p IN
        SELECT id, name, container_registry
        FROM public.projects
        WHERE container_registry IS NOT NULL
          AND container_registry <> 'null'::jsonb
          AND container_registry <> '{}'::jsonb
        ORDER BY name, id
    LOOP
        IF EXISTS (SELECT 1 FROM public.project_container_registry_relations WHERE project_id = p.id AND is_default) THEN
            CONTINUE;
        END IF;
        IF jsonb_typeof(p.container_registry) <> 'object' OR COALESCE(p.container_registry ->> 'registry', '') = '' THEN
            RAISE EXCEPTION 'projects.container_registry of the project % (%) has no registry: %', p.name, p.id, p.container_registry;
        END IF;
        SELECT n.id INTO target
        FROM public.container_registry_namespaces n
        JOIN public.container_registries s ON s.id = n.registry_id
        WHERE s.registry_name = p.container_registry ->> 'registry'
          AND n.namespace = COALESCE(p.container_registry ->> 'project', '');
        IF target IS NULL THEN
            RAISE EXCEPTION 'projects.container_registry of the project % (%) names a registry and a namespace that do not exist: %. Clear the value or create the namespace and run the migration again',
                p.name, p.id, p.container_registry;
        END IF;
        UPDATE public.project_container_registry_relations SET is_default = true
        WHERE project_id = p.id AND namespace_id = target;
        IF NOT FOUND THEN
            RAISE NOTICE 'projects.container_registry of the project % (%) names a namespace the project has no relation with, so the project has no default registry: %',
                p.name, p.id, p.container_registry;
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- A server, a namespace and a credential have no public read; only the images of a global
-- namespace are public, through the public edge of the namespace. The READ rows of the roles and
-- presets of the public scope are removed and the edges stay.
DELETE FROM public.permissions
WHERE entity_type = 'container_registry' AND permission = 1
  AND role_id IN (
      SELECT r.id FROM public.roles r
      JOIN public.global_entities ge ON ge.id = r.scope_id
      WHERE r.scope_type = 'global' AND ge.name = 'public');
DELETE FROM public.role_permission_presets
WHERE entity_type = 'container_registry' AND permission = 1
  AND role_preset_id IN (
      SELECT rp.id FROM public.role_presets rp
      JOIN public.global_entities ge ON ge.id = rp.scope_id
      WHERE rp.scope_type = 'global' AND ge.name = 'public');

-- A node of a registry that a row points at by a foreign key that cannot be deferred stops the
-- move of the node type: the foreign key has no ON UPDATE. The shares are moved below.
-- +goose StatementBegin
DO $$
DECLARE
    c record;
    type_column text;
    n bigint;
    found text := '';
BEGIN
    FOR c IN
        SELECT conrelid, conrelid::regclass::text AS table_name, conkey, confkey
        FROM pg_catalog.pg_constraint
        WHERE contype = 'f' AND confrelid = 'public.virtual_entities'::regclass AND NOT condeferrable
          AND array_length(conkey, 1) = 2 AND conrelid <> 'public.entity_shares'::regclass
        ORDER BY conrelid::regclass::text, conname
    LOOP
        SELECT a.attname INTO type_column
        FROM pg_catalog.pg_attribute a
        WHERE a.attrelid = c.conrelid
          AND a.attnum = c.conkey[array_position(c.confkey, (SELECT attnum FROM pg_catalog.pg_attribute WHERE attrelid = 'public.virtual_entities'::regclass AND attname = 'entity_type'))];
        EXECUTE format('SELECT count(*) FROM %s WHERE %I = ''container_registry''', c.table_name, type_column) INTO n;
        IF n > 0 THEN
            found := found || format('%s%s (%s rows)', CASE WHEN found = '' THEN '' ELSE ', ' END, c.table_name, n);
        END IF;
    END LOOP;
    IF found <> '' THEN
        RAISE EXCEPTION 'rows point at a container registry node, which v2 moves to the namespace type: %. Remove the rows and run the migration again', found;
    END IF;
END
$$;
-- +goose StatementEnd

-- The shares of a registry go to the namespace of the same id. The foreign keys of a share to
-- the node have no ON UPDATE and cannot be deferred, so they are dropped for the move and added
-- back with the definition they had.
CREATE TEMPORARY TABLE entity_share_node_constraints ON COMMIT DROP AS
SELECT conname::text AS name, pg_get_constraintdef(oid) AS definition
FROM pg_catalog.pg_constraint
WHERE conrelid = 'public.entity_shares'::regclass AND confrelid = 'public.virtual_entities'::regclass AND contype = 'f';

-- +goose StatementBegin
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT name FROM entity_share_node_constraints LOOP
        EXECUTE format('ALTER TABLE public.entity_shares DROP CONSTRAINT %I', c.name);
    END LOOP;
END
$$;
-- +goose StatementEnd

-- The ids of the registries are the ids of the namespaces now, so the permission graph names
-- them with the namespace entity type. A role that holds a permission on registries holds it
-- on namespaces, which is what an image read is decided on. The graph rows that point to the
-- node by its own id (memberships, scope bindings) need no change.
UPDATE public.virtual_entities SET entity_type = 'container_registry_namespace' WHERE entity_type = 'container_registry';
UPDATE public.entity_shares SET target_entity_type = 'container_registry_namespace' WHERE target_entity_type = 'container_registry';
UPDATE public.entity_shares SET recipient_entity_type = 'container_registry_namespace' WHERE recipient_entity_type = 'container_registry';

-- +goose StatementBegin
DO $$
DECLARE
    c record;
BEGIN
    FOR c IN SELECT name, definition FROM entity_share_node_constraints LOOP
        EXECUTE format('ALTER TABLE public.entity_shares ADD CONSTRAINT %I %s', c.name, c.definition);
    END LOOP;
END
$$;
-- +goose StatementEnd
UPDATE public.roles SET scope_type = 'container_registry_namespace' WHERE scope_type = 'container_registry';
UPDATE public.role_presets SET scope_type = 'container_registry_namespace' WHERE scope_type = 'container_registry';
UPDATE public.permissions SET entity_type = 'container_registry_namespace' WHERE entity_type = 'container_registry';
UPDATE public.role_permission_presets SET entity_type = 'container_registry_namespace' WHERE entity_type = 'container_registry';
UPDATE public.entity_labels SET entity_type = 'container_registry_namespace' WHERE entity_type = 'container_registry';
UPDATE public.entity_fields SET entity_type = 'container_registry_namespace' WHERE entity_type = 'container_registry';

-- The nodes of the new servers and credentials: the node, the self own and govern rows, and the
-- global scope owning and governing the entity.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'container_registry', id FROM public.container_registries
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'credential', id FROM public.credentials
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
WHERE ve.entity_type IN ('container_registry', 'credential')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
WHERE ve.entity_type IN ('container_registry', 'credential')
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT g.id, ve.id, false
FROM public.virtual_entities ve
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name = 'global'
) g
WHERE ve.entity_type IN ('container_registry', 'credential')
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, g.id, NULL
FROM public.virtual_entities ve
CROSS JOIN (
    SELECT v.id
    FROM public.virtual_entities v
    JOIN public.global_entities ge ON ge.id = v.entity_id
    WHERE v.entity_type = 'global' AND ge.name = 'global'
) g
WHERE ve.entity_type IN ('container_registry', 'credential')
ON CONFLICT DO NOTHING;

-- The namespace row keeps what is its own: the namespace, the namespace settings, `is_global`,
-- the webhook secret hash and the lifecycle.
ALTER TABLE public.container_registry_namespaces
    DROP COLUMN registry_name,
    DROP COLUMN url,
    DROP COLUMN type,
    DROP COLUMN ssl_verify,
    DROP COLUMN username,
    DROP COLUMN password,
    DROP COLUMN extra,
    DROP COLUMN server_settings,
    ALTER COLUMN registry_id SET NOT NULL,
    ADD CONSTRAINT fk_container_registry_namespaces_registry_id FOREIGN KEY (registry_id) REFERENCES public.container_registries(id) ON DELETE RESTRICT,
    ADD CONSTRAINT uq_container_registry_namespaces_registry_id_namespace UNIQUE (registry_id, namespace),
    ADD CONSTRAINT ck_container_registry_namespaces_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_container_registry_namespaces_state CHECK (state IN ('ready', 'purging')),
    ADD CONSTRAINT ck_container_registry_namespaces_purge_request CHECK (state <> 'purging' OR desired_state IS NOT NULL),
    ADD CONSTRAINT ck_container_registry_namespaces_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    ADD CONSTRAINT ck_container_registry_namespaces_settings_size CHECK (octet_length(settings::text) <= 8192),
    ADD CONSTRAINT ck_container_registry_namespaces_webhook_secret_hash CHECK (octet_length(webhook_secret_hash) = 32);

CREATE INDEX ix_container_registry_namespaces_settings ON public.container_registry_namespaces USING gin (settings jsonb_path_ops);
CREATE INDEX ix_container_registry_namespaces_created_at ON public.container_registry_namespaces USING btree (created_at, id);
CREATE INDEX ix_container_registry_namespaces_updated_at ON public.container_registry_namespaces USING btree (updated_at, id);
CREATE INDEX ix_container_registry_namespaces_desired_state ON public.container_registry_namespaces USING btree (id) WHERE desired_state IS NOT NULL;

-- The scan of a namespace (a field of the namespace): the whole namespace when `reference` is
-- NULL, else one image and tag. Only one whole scan runs at a time.
CREATE TABLE public.container_registry_namespace_scans (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    namespace_id uuid NOT NULL,
    reference character varying(512),
    cursor text,
    scanned_count integer DEFAULT 0 NOT NULL,
    skipped_count integer DEFAULT 0 NOT NULL,
    failed_count integer DEFAULT 0 NOT NULL,
    desired_state character varying(16),
    state character varying(16) DEFAULT 'pending' NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_container_registry_namespace_scans PRIMARY KEY (id),
    CONSTRAINT fk_container_registry_namespace_scans_namespace_id FOREIGN KEY (namespace_id) REFERENCES public.container_registry_namespaces(id) ON DELETE CASCADE,
    CONSTRAINT ck_container_registry_namespace_scans_desired_state CHECK (desired_state = 'succeeded'),
    CONSTRAINT ck_container_registry_namespace_scans_state CHECK (state IN ('pending', 'running', 'succeeded', 'failed')),
    CONSTRAINT ck_container_registry_namespace_scans_counts CHECK (scanned_count >= 0 AND skipped_count >= 0 AND failed_count >= 0)
);

CREATE INDEX ix_container_registry_namespace_scans_namespace_id_created_at ON public.container_registry_namespace_scans USING btree (namespace_id, created_at DESC, id);
CREATE INDEX ix_container_registry_namespace_scans_desired_state ON public.container_registry_namespace_scans USING btree (id) WHERE desired_state IS NOT NULL;
CREATE UNIQUE INDEX uq_container_registry_namespace_scans_whole_running ON public.container_registry_namespace_scans USING btree (namespace_id) WHERE reference IS NULL AND state IN ('pending', 'running');
