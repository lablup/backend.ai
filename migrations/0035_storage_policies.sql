-- The storage policy (the folder limits and the allowed operations), the storage profile (the
-- values a new folder takes) and the storage group (the volumes a policy and a profile apply to),
-- and the policy and profile ids of users, projects and domains.
-- domains.allowed_vfolder_hosts, projects.allowed_vfolder_hosts, the allowed_vfolder_hosts of the
-- keypair resource policies and the folder limits of the old policy tables stay: the last
-- migration of the series drops them. The column that puts a volume in a storage group is added
-- by the migration of the storage volume.

-- +goose Up

CREATE TABLE public.storage_policies (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(256) NOT NULL,
    is_user_default boolean DEFAULT false NOT NULL,
    is_project_default boolean DEFAULT false NOT NULL,
    max_vfolder_count integer,
    max_quota_scope_size bigint,
    permissions character varying(64)[] DEFAULT '{}' NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_policies PRIMARY KEY (id),
    CONSTRAINT uq_storage_policies_name UNIQUE (name),
    CONSTRAINT ck_storage_policies_max_vfolder_count CHECK (max_vfolder_count >= 0),
    CONSTRAINT ck_storage_policies_max_quota_scope_size CHECK (max_quota_scope_size >= 0),
    CONSTRAINT ck_storage_policies_permissions CHECK (permissions <@ ARRAY['create-vfolder', 'modify-vfolder', 'delete-vfolder', 'mount-in-session', 'upload-file', 'download-file', 'invite-others', 'set-user-specific-permission']::character varying[])
);

CREATE UNIQUE INDEX uq_storage_policies_is_user_default ON public.storage_policies USING btree (is_user_default) WHERE is_user_default;
CREATE UNIQUE INDEX uq_storage_policies_is_project_default ON public.storage_policies USING btree (is_project_default) WHERE is_project_default;

CREATE TABLE public.storage_profiles (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(256) NOT NULL,
    default_storage_volume_id uuid,
    default_mount_permission character varying(32),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_profiles PRIMARY KEY (id),
    CONSTRAINT uq_storage_profiles_name UNIQUE (name),
    CONSTRAINT fk_storage_profiles_default_storage_volume_id_storage_volumes FOREIGN KEY (default_storage_volume_id) REFERENCES public.storage_volumes(id) ON DELETE RESTRICT,
    CONSTRAINT ck_storage_profiles_default_mount_permission CHECK (default_mount_permission IN ('none', 'ro', 'rw'))
);

CREATE INDEX ix_storage_profiles_default_storage_volume_id ON public.storage_profiles USING btree (default_storage_volume_id);

CREATE TABLE public.storage_groups (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(64) NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_groups PRIMARY KEY (id),
    CONSTRAINT uq_storage_groups_name UNIQUE (name)
);

CREATE TABLE public.user_storage_group_assignments (
    user_id uuid NOT NULL,
    storage_group_id uuid NOT NULL,
    storage_policy_id uuid,
    storage_profile_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_user_storage_group_assignments PRIMARY KEY (user_id, storage_group_id),
    CONSTRAINT fk_user_storage_group_assignments_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT fk_user_storage_group_assignments_storage_group_id FOREIGN KEY (storage_group_id) REFERENCES public.storage_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_user_storage_group_assignments_storage_policy_id FOREIGN KEY (storage_policy_id) REFERENCES public.storage_policies(id) ON DELETE RESTRICT,
    CONSTRAINT fk_user_storage_group_assignments_storage_profile_id FOREIGN KEY (storage_profile_id) REFERENCES public.storage_profiles(id) ON DELETE RESTRICT,
    CONSTRAINT ck_user_storage_group_assignments_policy_or_profile CHECK (storage_policy_id IS NOT NULL OR storage_profile_id IS NOT NULL)
);

CREATE INDEX ix_user_storage_group_assignments_storage_group_id ON public.user_storage_group_assignments USING btree (storage_group_id);
CREATE INDEX ix_user_storage_group_assignments_storage_policy_id ON public.user_storage_group_assignments USING btree (storage_policy_id);
CREATE INDEX ix_user_storage_group_assignments_storage_profile_id ON public.user_storage_group_assignments USING btree (storage_profile_id);

CREATE TABLE public.project_storage_group_assignments (
    project_id uuid NOT NULL,
    storage_group_id uuid NOT NULL,
    storage_policy_id uuid,
    storage_profile_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_project_storage_group_assignments PRIMARY KEY (project_id, storage_group_id),
    CONSTRAINT fk_project_storage_group_assignments_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE,
    CONSTRAINT fk_project_storage_group_assignments_storage_group_id FOREIGN KEY (storage_group_id) REFERENCES public.storage_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_project_storage_group_assignments_storage_policy_id FOREIGN KEY (storage_policy_id) REFERENCES public.storage_policies(id) ON DELETE RESTRICT,
    CONSTRAINT fk_project_storage_group_assignments_storage_profile_id FOREIGN KEY (storage_profile_id) REFERENCES public.storage_profiles(id) ON DELETE RESTRICT,
    CONSTRAINT ck_project_storage_group_assignments_policy_or_profile CHECK (storage_policy_id IS NOT NULL OR storage_profile_id IS NOT NULL)
);

CREATE INDEX ix_project_storage_group_assignments_storage_group_id ON public.project_storage_group_assignments USING btree (storage_group_id);
CREATE INDEX ix_project_storage_group_assignments_storage_policy_id ON public.project_storage_group_assignments USING btree (storage_policy_id);
CREATE INDEX ix_project_storage_group_assignments_storage_profile_id ON public.project_storage_group_assignments USING btree (storage_profile_id);

CREATE TABLE public.domain_storage_group_assignments (
    domain_id uuid NOT NULL,
    storage_group_id uuid NOT NULL,
    storage_policy_id uuid,
    storage_profile_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_domain_storage_group_assignments PRIMARY KEY (domain_id, storage_group_id),
    CONSTRAINT fk_domain_storage_group_assignments_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE CASCADE,
    CONSTRAINT fk_domain_storage_group_assignments_storage_group_id FOREIGN KEY (storage_group_id) REFERENCES public.storage_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_domain_storage_group_assignments_storage_policy_id FOREIGN KEY (storage_policy_id) REFERENCES public.storage_policies(id) ON DELETE RESTRICT,
    CONSTRAINT fk_domain_storage_group_assignments_storage_profile_id FOREIGN KEY (storage_profile_id) REFERENCES public.storage_profiles(id) ON DELETE RESTRICT,
    CONSTRAINT ck_domain_storage_group_assignments_policy_or_profile CHECK (storage_policy_id IS NOT NULL OR storage_profile_id IS NOT NULL)
);

CREATE INDEX ix_domain_storage_group_assignments_storage_group_id ON public.domain_storage_group_assignments USING btree (storage_group_id);
CREATE INDEX ix_domain_storage_group_assignments_storage_policy_id ON public.domain_storage_group_assignments USING btree (storage_policy_id);
CREATE INDEX ix_domain_storage_group_assignments_storage_profile_id ON public.domain_storage_group_assignments USING btree (storage_profile_id);

ALTER TABLE public.users ADD COLUMN storage_policy_id uuid, ADD COLUMN storage_profile_id uuid;
ALTER TABLE public.projects ADD COLUMN storage_policy_id uuid, ADD COLUMN storage_profile_id uuid;
ALTER TABLE public.domains ADD COLUMN storage_policy_id uuid, ADD COLUMN storage_profile_id uuid;

-- +goose StatementBegin
DO $$
DECLARE
    dup text;
BEGIN
    SELECT n INTO dup FROM (
        SELECT name AS n FROM public.user_resource_policies
        UNION ALL
        SELECT 'project-' || name FROM public.project_resource_policies
    ) x GROUP BY n HAVING count(*) > 1 ORDER BY n LIMIT 1;
    IF dup IS NULL THEN
        SELECT name INTO dup FROM public.user_resource_policies WHERE name ~ '^permissions-[0-9]+$' ORDER BY name LIMIT 1;
    END IF;
    IF dup IS NOT NULL THEN
        RAISE EXCEPTION 'the storage policy name % is made from more than one policy of main', dup;
    END IF;
    SELECT 'project-' || name INTO dup FROM public.project_resource_policies WHERE length('project-' || name) > 256 ORDER BY name LIMIT 1;
    IF dup IS NOT NULL THEN
        RAISE EXCEPTION 'the storage policy name % is longer than 256 characters', dup;
    END IF;
END
$$;
-- +goose StatementEnd

-- One storage policy for each user policy (the name of the policy) and each project policy
-- (`project-` and the name). A limit of 0 or less is no limit.
INSERT INTO public.storage_policies (name, is_user_default, is_project_default, max_vfolder_count, max_quota_scope_size, created_at)
SELECT p.name, p.name = 'default', false,
       CASE WHEN p.max_vfolder_count > 0 THEN p.max_vfolder_count END,
       CASE WHEN p.max_quota_scope_size > 0 THEN p.max_quota_scope_size END,
       p.created_at
FROM public.user_resource_policies p
UNION ALL
SELECT 'project-' || p.name, false, p.name = 'default',
       CASE WHEN p.max_vfolder_count > 0 THEN p.max_vfolder_count END,
       CASE WHEN p.max_quota_scope_size > 0 THEN p.max_quota_scope_size END,
       p.created_at
FROM public.project_resource_policies p;

-- One storage group for each storage volume, of the same name, and the group of each volume.
ALTER TABLE public.storage_volumes ADD COLUMN IF NOT EXISTS storage_group_id uuid;

INSERT INTO public.storage_groups (name)
SELECT DISTINCT v.name FROM public.storage_volumes v;

UPDATE public.storage_volumes v SET storage_group_id = g.id FROM public.storage_groups g WHERE g.name = v.name;

ALTER TABLE public.storage_volumes
    ADD CONSTRAINT fk_storage_volumes_storage_group_id_storage_groups FOREIGN KEY (storage_group_id) REFERENCES public.storage_groups(id) ON DELETE RESTRICT;

CREATE INDEX IF NOT EXISTS ix_storage_volumes_storage_group_id ON public.storage_volumes USING btree (storage_group_id);

-- The allowed hosts of a domain, a project and a keypair resource policy. A host is the name of a
-- storage volume, after the first colon (`<proxy>:<volume>`). The users of a keypair policy are the users that have an active or
-- default keypair with the policy. A host with an empty list of operations has one row with no operation.
CREATE TEMPORARY TABLE pg_temp.host_permission (
    scope text NOT NULL,
    target_id uuid NOT NULL,
    source text NOT NULL,
    host text NOT NULL,
    permission text
) ON COMMIT DROP;

INSERT INTO pg_temp.host_permission (scope, target_id, source, host, permission)
SELECT 'domain', d.id, 'domain ' || d.name, h.key, p.permission
FROM public.domains d
CROSS JOIN LATERAL jsonb_each(d.allowed_vfolder_hosts) h
LEFT JOIN LATERAL jsonb_array_elements_text(h.value) AS p(permission) ON true;

INSERT INTO pg_temp.host_permission (scope, target_id, source, host, permission)
SELECT 'project', g.id, 'project ' || g.name, h.key, p.permission
FROM public.projects g
CROSS JOIN LATERAL jsonb_each(g.allowed_vfolder_hosts) h
LEFT JOIN LATERAL jsonb_array_elements_text(h.value) AS p(permission) ON true;

INSERT INTO pg_temp.host_permission (scope, target_id, source, host, permission)
SELECT 'user', k."user", 'the keypair resource policies of user ' || us.username, h.key, p.permission
FROM (SELECT DISTINCT kp."user", kp.resource_policy FROM public.keypairs kp WHERE kp.is_active OR kp.is_default) k
JOIN public.users us ON us.id = k."user"
JOIN public.keypair_resource_policies pol ON pol.name = k.resource_policy
CROSS JOIN LATERAL jsonb_each(pol.allowed_vfolder_hosts) h
LEFT JOIN LATERAL jsonb_array_elements_text(h.value) AS p(permission) ON true;

-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT source, host INTO bad FROM pg_temp.host_permission h
    WHERE NOT EXISTS (SELECT 1 FROM public.storage_volumes v WHERE v.name = substr(h.host, strpos(h.host, ':') + 1))
    ORDER BY source, host LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the allowed_vfolder_hosts of % has the host %, which no storage volume is named', bad.source, bad.host;
    END IF;
END
$$;
-- +goose StatementEnd

-- A target takes one assignment for each host, with the union of the operations of its sources.
CREATE TEMPORARY TABLE pg_temp.host_assignment (
    scope text NOT NULL,
    target_id uuid NOT NULL,
    storage_group_id uuid NOT NULL,
    permissions text[] NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.host_assignment (scope, target_id, storage_group_id, permissions)
SELECT h.scope, h.target_id, sg.id,
       COALESCE(array_agg(DISTINCT h.permission ORDER BY h.permission) FILTER (WHERE h.permission IS NOT NULL), ARRAY[]::text[])
FROM pg_temp.host_permission h
JOIN public.storage_groups sg ON sg.name = substr(h.host, strpos(h.host, ':') + 1)
GROUP BY h.scope, h.target_id, sg.id;

-- Assignments with the same operations share one policy.
CREATE TEMPORARY TABLE pg_temp.permission_policy (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name text NOT NULL,
    permissions text[] NOT NULL
) ON COMMIT DROP;

INSERT INTO pg_temp.permission_policy (name, permissions)
SELECT 'permissions-' || row_number() OVER (ORDER BY p.permissions::text), p.permissions
FROM (SELECT DISTINCT permissions FROM pg_temp.host_assignment) p;

INSERT INTO public.storage_policies (id, name, permissions)
SELECT id, name, permissions::character varying[] FROM pg_temp.permission_policy;

INSERT INTO public.user_storage_group_assignments (user_id, storage_group_id, storage_policy_id)
SELECT a.target_id, a.storage_group_id, pp.id
FROM pg_temp.host_assignment a JOIN pg_temp.permission_policy pp ON pp.permissions = a.permissions
WHERE a.scope = 'user';

INSERT INTO public.project_storage_group_assignments (project_id, storage_group_id, storage_policy_id)
SELECT a.target_id, a.storage_group_id, pp.id
FROM pg_temp.host_assignment a JOIN pg_temp.permission_policy pp ON pp.permissions = a.permissions
WHERE a.scope = 'project';

INSERT INTO public.domain_storage_group_assignments (domain_id, storage_group_id, storage_policy_id)
SELECT a.target_id, a.storage_group_id, pp.id
FROM pg_temp.host_assignment a JOIN pg_temp.permission_policy pp ON pp.permissions = a.permissions
WHERE a.scope = 'domain';

UPDATE public.users u
SET storage_policy_id = sp.id
FROM public.storage_policies sp
WHERE sp.name = u.resource_policy;

UPDATE public.projects g
SET storage_policy_id = sp.id
FROM public.storage_policies sp
WHERE sp.name = 'project-' || g.resource_policy;

ALTER TABLE public.users
    ALTER COLUMN storage_policy_id SET NOT NULL,
    ADD CONSTRAINT fk_users_storage_policy_id_storage_policies FOREIGN KEY (storage_policy_id) REFERENCES public.storage_policies(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_users_storage_profile_id_storage_profiles FOREIGN KEY (storage_profile_id) REFERENCES public.storage_profiles(id) ON DELETE RESTRICT;
ALTER TABLE public.projects
    ADD CONSTRAINT fk_projects_storage_policy_id_storage_policies FOREIGN KEY (storage_policy_id) REFERENCES public.storage_policies(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_projects_storage_profile_id_storage_profiles FOREIGN KEY (storage_profile_id) REFERENCES public.storage_profiles(id) ON DELETE RESTRICT;
ALTER TABLE public.domains
    ADD CONSTRAINT fk_domains_storage_policy_id_storage_policies FOREIGN KEY (storage_policy_id) REFERENCES public.storage_policies(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_domains_storage_profile_id_storage_profiles FOREIGN KEY (storage_profile_id) REFERENCES public.storage_profiles(id) ON DELETE RESTRICT;

CREATE INDEX ix_users_storage_policy_id ON public.users USING btree (storage_policy_id);
CREATE INDEX ix_users_storage_profile_id ON public.users USING btree (storage_profile_id);
CREATE INDEX ix_projects_storage_policy_id ON public.projects USING btree (storage_policy_id);
CREATE INDEX ix_projects_storage_profile_id ON public.projects USING btree (storage_profile_id);
CREATE INDEX ix_domains_storage_policy_id ON public.domains USING btree (storage_policy_id);
CREATE INDEX ix_domains_storage_profile_id ON public.domains USING btree (storage_profile_id);
