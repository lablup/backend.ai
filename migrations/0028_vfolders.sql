-- The vfolder is owned by a project (a personal vfolder by the personal project of its user), lives
-- on a storage volume by its id, and has the lifecycle columns of BEP-1086. The auto mounts and the
-- user mount policies follow. A vfolder that is `creating` was left by a create or clone that did not
-- end and becomes `failed`. A vfolder that is `delete-complete` is deleted with its auto mounts,
-- its mount policies, its shares, the roles scoped to it and their graph rows. Apply it with the
-- manager and the worker stopped.

-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    bad text;
    n_mounts bigint;
    n_models bigint;
    n_max_files bigint;
    n_max_size bigint;
    n_num_files bigint;
    n_cur_size bigint;
    n_last_used bigint;
    n_history bigint;
    n_changed bigint;
    n_creators bigint;
    n_emails bigint;
    n_creating bigint;
BEGIN
    SELECT string_agg(format('%s %s: %s', id, name, status), '; ' ORDER BY id)
    INTO bad
    FROM public.vfolders
    WHERE status NOT IN ('ready', 'creating', 'performing', 'cloning', 'mounted', 'error',
                         'delete-pending', 'delete-ongoing', 'delete-complete', 'delete-error');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a vfolder whose status has no counterpart: %', bad;
    END IF;

    SELECT string_agg(format('%s %s: group %s', v.id, v.name, v."group"), '; ' ORDER BY v.id)
    INTO bad
    FROM public.vfolders v
    WHERE v.status <> 'delete-complete' AND v.ownership_type = 'group'
      AND (v."group" IS NULL OR NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = v."group"));
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a vfolder of a group whose project is missing or does not exist: %', bad;
    END IF;

    -- A vfolder of a user is in the personal project of the user; main filled the group of these
    -- since b4c2e7f19a30, so a NULL or another project is data that was not written by main.
    SELECT string_agg(format('%s %s: user %s, project %s', v.id, v.name, v."user", v."group"), '; ' ORDER BY v.id)
    INTO bad
    FROM public.vfolders v
    WHERE v.status <> 'delete-complete' AND v.ownership_type = 'user'
      AND NOT EXISTS (
            SELECT 1 FROM public.projects p
            WHERE p.type = 'personal' AND p.creator_id = v."user" AND p.id = v."group");
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a vfolder of a user whose group is not the personal project of the user (the group is empty, another project, or the user has none): %', bad;
    END IF;

    SELECT string_agg(format('vfolder %s %s: %s', id, name, default_mount_permission), '; ' ORDER BY id)
    INTO bad
    FROM public.vfolders
    WHERE lower(default_mount_permission) NOT IN ('none', 'ro', 'rw', 'wd', 'rw_delete', 'owner_perm', 'read_write', 'read_only');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a vfolder with a mount permission that is not known: %', bad;
    END IF;

    SELECT string_agg(format('auto mount %s: %s', id, mount_permission), '; ' ORDER BY id)
    INTO bad
    FROM public.vfolder_auto_mounts
    WHERE lower(mount_permission) NOT IN ('ro', 'rw', 'wd', 'rw_delete', 'owner_perm', 'read_write', 'read_only');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a vfolder auto mount with a mount permission that is not known: %', bad;
    END IF;

    SELECT string_agg(format('policy of vfolder %s, user %s: %s', vfolder_id, user_id, permission), '; ' ORDER BY vfolder_id, user_id)
    INTO bad
    FROM public.vfolder_user_mount_policies
    WHERE lower(permission) NOT IN ('none', 'ro', 'rw', 'wd', 'rw_delete', 'owner_perm', 'read_write', 'read_only');
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a vfolder user mount policy with a permission that is not known: %', bad;
    END IF;

    SELECT string_agg(format('model card %s: vfolder %s', m.id, m.vfolder), '; ' ORDER BY m.id)
    INTO bad
    FROM public.model_cards m
    JOIN public.vfolders v ON v.id = m.vfolder
    WHERE v.status = 'delete-complete';
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a model card that points at a vfolder that is delete-complete: %', bad;
    END IF;

    -- What goes with a vfolder that is gone, besides its auto mounts and mount policies.
    SELECT count(*) INTO n_mounts FROM public.kernel_group_vfolder_mounts k
    JOIN public.vfolders v ON v.id = k.vfolder_id WHERE v.status = 'delete-complete';
    SELECT count(*) INTO n_models FROM public.deployment_revisions r
    JOIN public.vfolders v ON v.id = r.model WHERE v.status = 'delete-complete';
    IF n_mounts > 0 OR n_models > 0 THEN
        RAISE NOTICE 'a vfolder that is delete-complete goes with % kernel group mounts, and % deployment revisions lose their model', n_mounts, n_models;
    END IF;

    -- The values of the vfolders that stay and have no place in v2. The time of the last status
    -- change is kept as deleted_at of a vfolder whose delete was asked for.
    SELECT count(max_files), count(max_size), count(num_files), count(cur_size), count(last_used), count(status_history),
        count(status_changed) FILTER (WHERE status NOT IN ('delete-pending', 'delete-ongoing', 'delete-error')),
        count(*) FILTER (WHERE creator_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = v.creator_id)),
        count(*) FILTER (WHERE creator IS NOT NULL AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = v.creator_id))
    INTO n_max_files, n_max_size, n_num_files, n_cur_size, n_last_used, n_history, n_changed, n_creators, n_emails
    FROM public.vfolders v
    WHERE status <> 'delete-complete';
    IF n_max_files + n_max_size + n_num_files + n_cur_size + n_last_used + n_history + n_changed + n_creators + n_emails > 0 THEN
        RAISE NOTICE 'vfolders lose values that v2 does not keep: % max_files, % max_size, % num_files, % cur_size, % last_used, % status_history, % status_changed, % creator_id of no user, % creator emails of vfolders left with no creator (a vfolder may count in both)',
            n_max_files, n_max_size, n_num_files, n_cur_size, n_last_used, n_history, n_changed, n_creators, n_emails;
    END IF;

    SELECT count(*) INTO n_creating FROM public.vfolders WHERE status = 'creating';
    IF n_creating > 0 THEN
        RAISE NOTICE '% vfolders that were creating are failed: their create or clone did not end', n_creating;
    END IF;
END
$$;
-- +goose StatementEnd

-- A vfolder that is gone: its auto mounts, mount policies and mounts go by foreign key. The nodes
-- of the entities that go with it and their labels are removed here: the vfolder, its auto
-- mounts, and, transitively, the roles scoped to them and the shares naming them.
CREATE TEMPORARY TABLE pg_temp.gone_keys (entity_type text NOT NULL, entity_id uuid NOT NULL);

WITH RECURSIVE keys (entity_type, entity_id) AS (
    SELECT 'vfolder', v.id FROM public.vfolders v WHERE v.status = 'delete-complete'
    UNION ALL
    SELECT 'vfolder_auto_mount', m.id FROM public.vfolder_auto_mounts m
    JOIN public.vfolders v ON v.id = m.vfolder_id WHERE v.status = 'delete-complete'
    UNION
    SELECT x.entity_type, x.entity_id
    FROM keys k
    CROSS JOIN LATERAL (
        SELECT 'role'::text AS entity_type, r.id AS entity_id FROM public.roles r
        WHERE r.scope_type = k.entity_type AND r.scope_id = k.entity_id
        UNION ALL
        SELECT 'entity_share', s.id FROM public.entity_shares s
        WHERE (s.target_entity_type = k.entity_type AND s.target_entity_id = k.entity_id)
           OR (s.recipient_entity_type = k.entity_type AND s.recipient_entity_id = k.entity_id)
    ) x
)
INSERT INTO pg_temp.gone_keys SELECT DISTINCT entity_type, entity_id FROM keys;

DELETE FROM public.entity_labels l USING pg_temp.gone_keys g WHERE l.entity_type = g.entity_type AND l.entity_id = g.entity_id;
DELETE FROM public.entity_fields f USING pg_temp.gone_keys g WHERE f.entity_type = g.entity_type AND f.entity_id = g.entity_id::text;
DELETE FROM public.virtual_entities n USING pg_temp.gone_keys g WHERE n.entity_type = g.entity_type AND n.entity_id = g.entity_id;

DROP TABLE pg_temp.gone_keys;

-- +goose StatementBegin
DO $$
DECLARE
    removed bigint;
BEGIN
    DELETE FROM public.vfolders WHERE status = 'delete-complete';
    GET DIAGNOSTICS removed = ROW_COUNT;
    IF removed > 0 THEN
        RAISE NOTICE 'deleted % vfolders that are delete-complete, with their auto mounts, mount policies, shares and roles', removed;
    END IF;
END
$$;
-- +goose StatementEnd

-- The predicate of this index reads the status that the UPDATE below changes.
DROP INDEX public.uq_vfolders_project_name;

-- The project is the personal project of the user or the group; the volume is the name after the
-- first colon of the host (an unmanaged vfolder has a path instead). deleted_at is the time of the
-- last status change, and a purge in progress or failed is a purge request. The mount permission
-- is the one VFolderMountPolicy reads: `wd` and the other spellings are `rw`. A creator that is not
-- a user any more is an empty creator, as the foreign key would make it.
ALTER TABLE public.vfolders
    ADD COLUMN project_id uuid,
    ADD COLUMN source_vfolder_id uuid,
    ADD COLUMN desired_state character varying(16),
    ADD COLUMN force_requested_at timestamp with time zone,
    ADD COLUMN deleted_at timestamp with time zone;

UPDATE public.vfolders v
SET project_id = v."group",
    unmanaged_path = NULLIF(v.unmanaged_path, ''),
    storage_volume_id = CASE WHEN NULLIF(v.unmanaged_path, '') IS NULL
        THEN (SELECT s.id FROM public.storage_volumes s WHERE s.name = substr(v.host, strpos(v.host, ':') + 1)) END,
    deleted_at = CASE WHEN v.status IN ('delete-pending', 'delete-ongoing', 'delete-error')
        THEN COALESCE(v.status_changed, v.updated_at) END,
    desired_state = CASE WHEN v.status IN ('delete-ongoing', 'delete-error') THEN 'purged' END,
    status = CASE v.status
        WHEN 'creating' THEN 'failed'
        WHEN 'error' THEN 'failed'
        WHEN 'delete-pending' THEN 'deleted'
        WHEN 'delete-ongoing' THEN 'purging'
        WHEN 'delete-error' THEN 'purging'
        ELSE 'ready'
    END,
    default_mount_permission = CASE lower(v.default_mount_permission)
        WHEN 'wd' THEN 'rw'
        WHEN 'rw_delete' THEN 'rw'
        WHEN 'owner_perm' THEN 'rw'
        WHEN 'read_write' THEN 'rw'
        WHEN 'read_only' THEN 'ro'
        ELSE lower(v.default_mount_permission)
    END,
    creator_id = CASE WHEN EXISTS (SELECT 1 FROM public.users u WHERE u.id = v.creator_id) THEN v.creator_id END;

ALTER TABLE public.vfolders RENAME COLUMN status TO state;

ALTER TABLE public.vfolders
    DROP COLUMN host,
    DROP COLUMN domain_name,
    DROP COLUMN creator,
    DROP COLUMN ownership_type,
    DROP COLUMN "user",
    DROP COLUMN "group",
    DROP COLUMN status_history,
    DROP COLUMN status_changed,
    DROP COLUMN max_files,
    DROP COLUMN max_size,
    DROP COLUMN num_files,
    DROP COLUMN cur_size,
    DROP COLUMN last_used,
    ALTER COLUMN project_id SET NOT NULL,
    ALTER COLUMN state DROP DEFAULT,
    ALTER COLUMN state TYPE character varying(16),
    ALTER COLUMN usage_mode TYPE character varying(16) USING usage_mode::text,
    ALTER COLUMN usage_mode SET DEFAULT 'general',
    ALTER COLUMN default_mount_permission TYPE character varying(16),
    ALTER COLUMN cloneable SET DEFAULT false;

DROP TYPE public.vfolderownershiptype;
DROP TYPE public.vfolderusagemode;

DROP INDEX IF EXISTS public.ix_vfolders_status;

ALTER TABLE public.vfolders
    ADD CONSTRAINT fk_vfolders_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_vfolders_creator_id_users FOREIGN KEY (creator_id) REFERENCES public.users(id) ON DELETE SET NULL,
    ADD CONSTRAINT fk_vfolders_source_vfolder_id_vfolders FOREIGN KEY (source_vfolder_id) REFERENCES public.vfolders(id) ON DELETE SET NULL,
    ADD CONSTRAINT ck_vfolders_state CHECK (state IN ('creating', 'ready', 'failed', 'deleted', 'purging')),
    ADD CONSTRAINT ck_vfolders_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_vfolders_deleted_at CHECK ((state IN ('deleted', 'purging')) = (deleted_at IS NOT NULL)),
    ADD CONSTRAINT ck_vfolders_purge_request CHECK ((desired_state IS NULL OR state <> 'creating') AND (state <> 'purging' OR desired_state IS NOT NULL)),
    ADD CONSTRAINT ck_vfolders_location CHECK (num_nonnulls(storage_volume_id, unmanaged_path) = 1),
    ADD CONSTRAINT ck_vfolders_usage_mode CHECK (usage_mode IN ('general', 'model', 'data')),
    ADD CONSTRAINT ck_vfolders_default_mount_permission CHECK (default_mount_permission IN ('none', 'ro', 'rw'));

-- A deleted vfolder keeps its name, so a restore does not fail on the name; a purge gives it up.
CREATE UNIQUE INDEX uq_vfolders_project_id_name ON public.vfolders USING btree (project_id, name) WHERE (state <> 'purging');

CREATE INDEX ix_vfolders_project_id ON public.vfolders USING btree (project_id);
CREATE INDEX ix_vfolders_storage_volume_id ON public.vfolders USING btree (storage_volume_id);
CREATE INDEX IF NOT EXISTS ix_vfolders_creator_id ON public.vfolders USING btree (creator_id);
CREATE INDEX ix_vfolders_source_vfolder_id ON public.vfolders USING btree (source_vfolder_id);
CREATE INDEX ix_vfolders_state ON public.vfolders USING btree (state);
CREATE INDEX ix_vfolders_created_at ON public.vfolders USING btree (created_at, id);
CREATE INDEX ix_vfolders_updated_at ON public.vfolders USING btree (updated_at, id);
CREATE INDEX ix_vfolders_deleted_at ON public.vfolders USING btree (deleted_at);
CREATE INDEX ix_vfolders_desired_state ON public.vfolders USING btree (id) WHERE (desired_state IS NOT NULL);
CREATE INDEX ix_vfolders_creating ON public.vfolders USING btree (id) WHERE (state = 'creating');

-- Whether a kernel mounts a vfolder is read from kernel_group_vfolder_mounts; the table was only declared.
DROP TABLE public.vfolder_attachment;

-- vfolder auto mounts: (scope_type, scope_id) is a project or a user.
-- +goose StatementBegin
DO $$
DECLARE
    bad text;
BEGIN
    SELECT string_agg(format('%s: %s %s', m.id, m.scope_type, m.scope_id), '; ' ORDER BY m.id)
    INTO bad
    FROM public.vfolder_auto_mounts m
    WHERE m.scope_type NOT IN ('project', 'user')
       OR (m.scope_type = 'project' AND NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = m.scope_id))
       OR (m.scope_type = 'user' AND NOT EXISTS (SELECT 1 FROM public.users u WHERE u.id = m.scope_id));
    IF bad IS NOT NULL THEN
        RAISE EXCEPTION 'a vfolder auto mount whose scope is neither a project nor a user that exists: %', bad;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.vfolder_auto_mounts
    ADD COLUMN project_id uuid,
    ADD COLUMN user_id uuid,
    ADD COLUMN state character varying(16) DEFAULT 'ready' NOT NULL;

UPDATE public.vfolder_auto_mounts
SET project_id = CASE WHEN scope_type = 'project' THEN scope_id END,
    user_id = CASE WHEN scope_type = 'user' THEN scope_id END,
    state = CASE WHEN deleted_at IS NULL THEN 'ready' ELSE 'deleted' END,
    mount_permission = CASE lower(mount_permission)
        WHEN 'ro' THEN 'ro'
        WHEN 'read_only' THEN 'ro'
        ELSE 'rw'
    END;

ALTER TABLE public.vfolder_auto_mounts DROP CONSTRAINT IF EXISTS fk_vfolder_auto_mounts_scope_type_virtual_entities;
DROP INDEX IF EXISTS public.uq_vfolder_auto_mounts_live_destination;
DROP INDEX IF EXISTS public.uq_vfolder_auto_mounts_live_vfolder;

ALTER TABLE public.vfolder_auto_mounts
    DROP COLUMN scope_type,
    DROP COLUMN scope_id,
    ALTER COLUMN mount_permission TYPE character varying(16),
    ADD CONSTRAINT fk_vfolder_auto_mounts_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_vfolder_auto_mounts_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    ADD CONSTRAINT ck_vfolder_auto_mounts_scope CHECK (num_nonnulls(project_id, user_id) = 1),
    ADD CONSTRAINT ck_vfolder_auto_mounts_state CHECK (state IN ('ready', 'deleted')),
    ADD CONSTRAINT ck_vfolder_auto_mounts_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL)),
    ADD CONSTRAINT ck_vfolder_auto_mounts_mount_permission CHECK (mount_permission IN ('ro', 'rw'));

CREATE UNIQUE INDEX uq_vfolder_auto_mounts_project_id_vfolder_id ON public.vfolder_auto_mounts USING btree (project_id, vfolder_id) WHERE (state = 'ready');
CREATE UNIQUE INDEX uq_vfolder_auto_mounts_project_id_mount_destination ON public.vfolder_auto_mounts USING btree (project_id, mount_destination) WHERE (state = 'ready');
CREATE UNIQUE INDEX uq_vfolder_auto_mounts_user_id_vfolder_id ON public.vfolder_auto_mounts USING btree (user_id, vfolder_id) WHERE (state = 'ready');
CREATE UNIQUE INDEX uq_vfolder_auto_mounts_user_id_mount_destination ON public.vfolder_auto_mounts USING btree (user_id, mount_destination) WHERE (state = 'ready');

CREATE INDEX ix_vfolder_auto_mounts_vfolder_id ON public.vfolder_auto_mounts USING btree (vfolder_id);
CREATE INDEX ix_vfolder_auto_mounts_project_id ON public.vfolder_auto_mounts USING btree (project_id);
CREATE INDEX ix_vfolder_auto_mounts_user_id ON public.vfolder_auto_mounts USING btree (user_id);
CREATE INDEX ix_vfolder_auto_mounts_created_at ON public.vfolder_auto_mounts USING btree (created_at, id);
CREATE INDEX ix_vfolder_auto_mounts_updated_at ON public.vfolder_auto_mounts USING btree (updated_at, id);
CREATE INDEX ix_vfolder_auto_mounts_mount_destination ON public.vfolder_auto_mounts USING btree (mount_destination);
CREATE INDEX ix_vfolder_auto_mounts_deleted_at ON public.vfolder_auto_mounts USING btree (deleted_at);

-- vfolder user mount policies: the pair of the vfolder and the user is the key; the row has no id of
-- its own, so the field rows of the graph that named it go.
DELETE FROM public.entity_fields WHERE field_type = 'vfolder_mount_policy';

UPDATE public.vfolder_user_mount_policies
SET permission = CASE lower(permission)
    WHEN 'wd' THEN 'rw'
    WHEN 'rw_delete' THEN 'rw'
    WHEN 'owner_perm' THEN 'rw'
    WHEN 'read_write' THEN 'rw'
    WHEN 'read_only' THEN 'ro'
    ELSE lower(permission)
END;

ALTER TABLE public.vfolder_user_mount_policies
    DROP CONSTRAINT pk_vfolder_user_mount_policies,
    DROP CONSTRAINT IF EXISTS uq_vfolder_user_mount_policies_vfolder_id,
    DROP COLUMN id,
    ALTER COLUMN permission TYPE character varying(16),
    ADD CONSTRAINT pk_vfolder_user_mount_policies PRIMARY KEY (vfolder_id, user_id),
    ADD CONSTRAINT ck_vfolder_user_mount_policies_permission CHECK (permission IN ('none', 'ro', 'rw'));

CREATE INDEX ix_vfolder_user_mount_policies_user_id ON public.vfolder_user_mount_policies USING btree (user_id);
