-- The entity extension columns of container registries and the credentials they use (BEP-1096).
--
-- A registry names its entity extension in `type` and keeps the values only that entity extension
-- reads in `settings`. The login moves from username, password and extra to a credential row
-- (`credential_id`, NULL is anonymous access). The secret of the harbor2 webhook is kept as a
-- SHA-256 hash. The column `project` is renamed `namespace`.
--
-- Every `extra` key moves or the migration fails naming it. A key that another type than the
-- registry's own uses is dropped, as the code of `main` ignores it. The failure messages list
-- the rows to fix, and a fix on `main` before the upgrade lets this migration pass.

-- +goose Up

CREATE TABLE public.credentials (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    type character varying(16) NOT NULL,
    principal character varying(255) NOT NULL,
    secret text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_credentials PRIMARY KEY (id),
    CONSTRAINT ck_credentials_type CHECK (type IN ('basic', 'token', 'aws_key'))
);

ALTER TABLE public.container_registries RENAME COLUMN project TO namespace;
ALTER INDEX public.ix_container_registries_project RENAME TO ix_container_registries_namespace;

ALTER TABLE public.container_registries
    ADD COLUMN settings jsonb DEFAULT '{}' NOT NULL,
    ADD COLUMN credential_id uuid,
    ADD COLUMN webhook_secret_hash bytea,
    ALTER COLUMN type DROP DEFAULT;

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    -- extra must be an object (or empty) and hold only the keys of main, with string values.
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
      AND e.key NOT IN ('access_key', 'secret_access_key', 'region', 'entity_type', 'api_endpoint', 'webhook_auth_header')
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.extra of the registry % (%) has the key %, which v2 has no place for: remove the key and run the migration again',
            bad.registry_name, bad.id, bad.key;
    END IF;

    SELECT r.registry_name, r.id, e.key INTO bad
    FROM public.container_registries r
    CROSS JOIN LATERAL jsonb_each(CASE WHEN jsonb_typeof(r.extra::jsonb) = 'object' THEN r.extra::jsonb ELSE '{}'::jsonb END) AS e(key, value)
    WHERE e.value <> 'null'::jsonb AND jsonb_typeof(e.value) <> 'string'
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.extra.% of the registry % (%) is not a string', bad.key, bad.registry_name, bad.id;
    END IF;

    SELECT r.registry_name, r.id INTO bad
    FROM public.container_registries r
    WHERE r.type IN ('ecr', 'ecr-public')
      AND (COALESCE(r.extra::jsonb ->> 'access_key', '') = '') <> (COALESCE(r.extra::jsonb ->> 'secret_access_key', '') = '')
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.extra of the registry % (%) has only one of access_key and secret_access_key', bad.registry_name, bad.id;
    END IF;
    -- main sends the username and the password of an ecr registry in the scan, and v2 takes the
    -- AWS keys of extra only.
    SELECT r.registry_name, r.id INTO bad
    FROM public.container_registries r
    WHERE r.type IN ('ecr', 'ecr-public')
      AND (COALESCE(r.username, '') <> '' OR COALESCE(r.password, '') <> '')
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries of the registry % (%) is an ecr registry with a username or a password, which v2 has no place for: its login is the AWS keys of extra; remove them and run the migration again',
            bad.registry_name, bad.id;
    END IF;

    -- main reads the project of a local registry (the name of its images), and v2 takes no
    -- namespace there. Its username and password are not used by main and are dropped.
    SELECT r.registry_name, r.id INTO bad
    FROM public.container_registries r
    WHERE r.type = 'local' AND COALESCE(r.namespace, '') <> ''
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'container_registries.project of the local registry % (%) is set, which v2 has no place for: remove it and run the migration again',
            bad.registry_name, bad.id;
    END IF;
END
$$;
-- +goose StatementEnd

-- A credential per registry that has a login: an AWS key pair of an ecr registry, else the
-- password (a token for github and gitlab, a basic login otherwise). The secret moves as it
-- is, an unmarked value that the BEP-1065 re-encryption converts. A username without a
-- password is no login.
WITH src AS MATERIALIZED (
    SELECT r.id AS registry_id,
           public.uuid_generate_v7() AS credential_id,
           CASE
               WHEN r.type IN ('ecr', 'ecr-public') THEN 'aws_key'
               WHEN r.type IN ('github', 'gitlab') THEN 'token'
               ELSE 'basic'
           END AS kind,
           CASE
               WHEN r.type IN ('ecr', 'ecr-public') THEN r.extra::jsonb ->> 'access_key'
               ELSE COALESCE(r.username, '')
           END AS principal,
           CASE
               WHEN r.type IN ('ecr', 'ecr-public') THEN r.extra::jsonb ->> 'secret_access_key'
               WHEN r.type = 'local' THEN NULL
               ELSE r.password
           END AS secret
    FROM public.container_registries r
), made AS (
    INSERT INTO public.credentials (id, type, principal, secret)
    SELECT credential_id, kind, principal, secret
    FROM src
    WHERE COALESCE(secret, '') <> ''
    RETURNING id
)
UPDATE public.container_registries r
SET credential_id = src.credential_id
FROM src
WHERE r.id = src.registry_id AND COALESCE(src.secret, '') <> '';

UPDATE public.container_registries r
SET settings = CASE r.type
        WHEN 'github' THEN jsonb_strip_nulls(jsonb_build_object('owner_kind', r.extra::jsonb ->> 'entity_type'))
        WHEN 'gitlab' THEN jsonb_strip_nulls(jsonb_build_object('api_endpoint', r.extra::jsonb ->> 'api_endpoint'))
        WHEN 'ecr' THEN jsonb_strip_nulls(jsonb_build_object('region', r.extra::jsonb ->> 'region'))
        WHEN 'ecr-public' THEN jsonb_strip_nulls(jsonb_build_object('region', r.extra::jsonb ->> 'region'))
        ELSE '{}'::jsonb
    END
WHERE r.extra IS NOT NULL;

UPDATE public.container_registries r
SET webhook_secret_hash = sha256(convert_to(r.extra::jsonb ->> 'webhook_auth_header', 'UTF8'))
WHERE r.type = 'harbor2' AND COALESCE(r.extra::jsonb ->> 'webhook_auth_header', '') <> '';

-- An empty namespace is NULL. The Docker Hub (a docker registry on a *.docker.io host) lists
-- the repositories of the username in main, so the username becomes its namespace.
UPDATE public.container_registries SET namespace = NULL WHERE namespace = '';

UPDATE public.container_registries
SET namespace = username
WHERE type = 'docker' AND namespace IS NULL AND COALESCE(username, '') <> ''
  AND url ~* '^[a-z][a-z0-9+.-]*://[^/:@?#]*\.docker\.io([:/?#]|$)';

-- +goose StatementBegin
DO $$
DECLARE
    dup text;
BEGIN
    SELECT string_agg(format('%s / %s (%s registries)', registry_name, COALESCE(namespace, '<none>'), n), ', ' ORDER BY registry_name, namespace)
    INTO dup
    FROM (
        SELECT registry_name, namespace, count(*) AS n
        FROM public.container_registries
        GROUP BY registry_name, namespace
        HAVING count(*) > 1
    ) d;
    IF dup IS NOT NULL THEN
        RAISE EXCEPTION 'container_registries has registries with the same registry_name and namespace: %. Change the name or the namespace of all but one and run the migration again', dup;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.container_registries
    DROP COLUMN username,
    DROP COLUMN password,
    DROP COLUMN extra,
    ADD CONSTRAINT uq_container_registries_registry_name_namespace UNIQUE NULLS NOT DISTINCT (registry_name, namespace),
    ADD CONSTRAINT fk_container_registries_credential_id FOREIGN KEY (credential_id) REFERENCES public.credentials(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_container_registries_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    ADD CONSTRAINT ck_container_registries_settings_size CHECK (octet_length(settings::text) <= 8192),
    ADD CONSTRAINT ck_container_registries_webhook_secret_hash CHECK (octet_length(webhook_secret_hash) = 32);

CREATE INDEX ix_container_registries_settings ON public.container_registries USING gin (settings jsonb_path_ops);
CREATE INDEX ix_container_registries_credential_id ON public.container_registries USING btree (credential_id) WHERE credential_id IS NOT NULL;
