-- The users and the projects take the lifecycle columns of the other entities (BEP-1086,
-- BEP-1087): `state`, `desired_state` and `deleted_at` replace `status`, and the domain is
-- referred to by its id. The columns the
-- policy and registry migrations read (`resource_policy`, `sudo_session_enabled`,
-- `container_gids`, `total_resource_slots`, `container_registry`) and `keypairs` stay.
-- Apply it with the manager and the worker stopped: the column names change.

-- +goose Up

-- users: the status becomes state, is_active and email_verified.
ALTER TABLE public.users
    ADD COLUMN is_active boolean DEFAULT true NOT NULL,
    ADD COLUMN email_verified boolean DEFAULT false NOT NULL,
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN deleted_at timestamp with time zone;

-- inactive and deleted keep no record of the email verification, so they count as verified.
UPDATE public.users
SET state = CASE status WHEN 'deleted' THEN 'deleted' WHEN 'purging' THEN 'purging' WHEN 'purge-error' THEN 'purging' ELSE 'ready' END,
    desired_state = CASE WHEN status IN ('purging', 'purge-error') THEN 'purged' END,
    is_active = (status <> 'inactive'),
    email_verified = (status <> 'before-verification'),
    deleted_at = CASE WHEN status IN ('deleted', 'purging', 'purge-error') THEN now() END;

-- +goose StatementBegin
DO $$
DECLARE
    dropped bigint;
BEGIN
    SELECT count(*) INTO dropped FROM public.users WHERE status_info IS NOT NULL AND status_info <> '';
    RAISE NOTICE 'dropped users.status_info of % users', dropped;
END
$$;
-- +goose StatementEnd
ALTER TABLE public.users
    ALTER COLUMN role TYPE character varying(16) USING role::text,
    DROP COLUMN status,
    DROP COLUMN status_info,
    DROP COLUMN domain_name;
ALTER TABLE public.users RENAME COLUMN integration_id TO integration_name;
ALTER TABLE public.users RENAME COLUMN allowed_client_ip TO allowed_client_ips;
DROP TYPE public.userstatus;
DROP TYPE public.userrole;

DROP INDEX public.ix_users_email;
ALTER TABLE public.users
    ADD CONSTRAINT uq_users_email UNIQUE (email),
    ADD CONSTRAINT ck_users_state CHECK (state IN ('ready', 'deleted', 'purging')),
    ADD CONSTRAINT ck_users_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_users_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_users_purge_request CHECK (state <> 'purging' OR desired_state IS NOT NULL),
    ADD CONSTRAINT ck_users_role CHECK (role IN ('superadmin', 'admin', 'user', 'monitor'));
CREATE INDEX ix_users_created_at ON public.users USING btree (created_at, id);
CREATE INDEX ix_users_updated_at ON public.users USING btree (updated_at, id);
CREATE INDEX ix_users_desired_state ON public.users USING btree (id) WHERE desired_state IS NOT NULL;

-- projects: the domain is referred to by its id, and the status and is_active become state.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(p.id::text || ' (' || p.name || ') type ' || p.type, ', ' ORDER BY p.id) INTO bad
    FROM public.projects p
    WHERE p.type NOT IN ('general', 'model-store', 'personal');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'projects with a type outside general, model-store and personal: %', bad;
    END IF;

    SELECT string_agg(p.id::text || ' (' || p.name || ') status ' || p.status, ', ' ORDER BY p.id) INTO bad
    FROM public.projects p
    WHERE p.status NOT IN ('active', 'deleted', 'purging', 'purge-error');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'projects with a status outside active, deleted, purging and purge-error: %', bad;
    END IF;

    -- A project that has dotfiles needs the auto generated files that replace them.
    SELECT string_agg(p.id::text || ' (' || p.name || ')', ', ' ORDER BY p.id) INTO bad
    FROM public.projects p
    WHERE p.dotfiles NOT IN ('\x90'::bytea, ''::bytea)
      AND NOT EXISTS (SELECT 1 FROM public.auto_generated_files f WHERE f.entity_type = 'project' AND f.entity_id = p.id);
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'projects with dotfiles and no auto generated file: %. Create the auto generated files of the project, or clear its dotfiles if the value is not needed', bad;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.projects
    ADD COLUMN domain_id uuid,
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL,
    ADD COLUMN deleted_at timestamp with time zone;

UPDATE public.projects p SET domain_id = d.id FROM public.domains d WHERE d.name = p.domain_name;

-- A project that was active without is_active true was inactive, as main lists a project as active
-- only with is_active true: it starts as deleted, like a domain.
UPDATE public.projects
SET state = CASE
        WHEN status IN ('purging', 'purge-error') THEN 'purging'
        WHEN status = 'deleted' OR is_active IS DISTINCT FROM true THEN 'deleted'
        ELSE 'ready'
    END,
    desired_state = CASE WHEN status IN ('purging', 'purge-error') THEN 'purged' END,
    deleted_at = CASE WHEN status <> 'active' OR is_active IS DISTINCT FROM true THEN now() END;

ALTER TABLE public.projects
    ALTER COLUMN domain_id SET NOT NULL,
    ALTER COLUMN type TYPE character varying(16),
    DROP COLUMN is_active,
    DROP COLUMN status,
    DROP COLUMN domain_name,
    DROP COLUMN dotfiles;
ALTER TABLE public.projects RENAME COLUMN integration_id TO integration_name;

ALTER TABLE public.projects
    ADD CONSTRAINT fk_projects_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE RESTRICT,
    ADD CONSTRAINT uq_projects_domain_id_name UNIQUE (domain_id, name),
    ADD CONSTRAINT ck_projects_type CHECK (type IN ('general', 'model-store', 'personal')),
    ADD CONSTRAINT ck_projects_state CHECK (state IN ('ready', 'deleted', 'purging')),
    ADD CONSTRAINT ck_projects_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_projects_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_projects_purge_request CHECK (state <> 'purging' OR desired_state IS NOT NULL);
CREATE INDEX ix_projects_created_at ON public.projects USING btree (created_at, id);
CREATE INDEX ix_projects_updated_at ON public.projects USING btree (updated_at, id);
CREATE INDEX ix_projects_desired_state ON public.projects USING btree (id) WHERE desired_state IS NOT NULL;
CREATE INDEX ix_projects_creator_id ON public.projects USING btree (creator_id);

-- The membership of a user in a project is in the permission graph. A pair the graph does not
-- hold is lost with the table, so it is logged first.
-- +goose StatementBegin
DO $$
DECLARE
    lost record;
BEGIN
    FOR lost IN
        SELECT a.user_id, a.group_id
        FROM public.association_groups_users a
        WHERE NOT EXISTS (
            SELECT 1
            FROM public.virtual_entities governor
            JOIN public.scope_bindings sb ON sb.scope_entity_id = governor.id
            JOIN public.entity_memberships em ON em.virtual_entity_id = sb.virtual_entity_id
            JOIN public.virtual_entities member ON member.id = em.member_entity_id
            WHERE governor.entity_type = 'project' AND governor.entity_id = a.group_id
              AND member.entity_type = 'user' AND member.entity_id = a.user_id)
        ORDER BY a.group_id, a.user_id
    LOOP
        RAISE NOTICE 'association_groups_users: user % of project % is not a member in the permission graph', lost.user_id, lost.group_id;
    END LOOP;
END
$$;
-- +goose StatementEnd
DROP TABLE public.association_groups_users;
