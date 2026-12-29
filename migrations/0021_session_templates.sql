-- The session template keeps its settings in rows: one kernel group per role, like the kernel groups
-- of a session, instead of a JSON document. The documents are converted here and then dropped.

-- +goose Up

CREATE TABLE public.session_template_agent_relations (
    session_template_id uuid NOT NULL,
    agent_id uuid NOT NULL,
    CONSTRAINT pk_session_template_agent_relations PRIMARY KEY (session_template_id, agent_id),
    CONSTRAINT fk_session_template_agent_relations_session_template_id FOREIGN KEY (session_template_id) REFERENCES public.session_templates(id) ON DELETE CASCADE,
    CONSTRAINT fk_session_template_agent_relations_agent_id_agents FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE
);

CREATE INDEX ix_session_template_agent_relations_agent_id ON public.session_template_agent_relations USING btree (agent_id);

CREATE TABLE public.session_template_kernel_groups (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    session_template_id uuid NOT NULL,
    role character varying(16) NOT NULL,
    replica_count integer NOT NULL,
    image_id uuid,
    shmem bigint,
    startup_command text,
    bootstrap_script text,
    CONSTRAINT pk_session_template_kernel_groups PRIMARY KEY (id),
    CONSTRAINT uq_session_template_kernel_groups_session_template_id UNIQUE (session_template_id, role),
    CONSTRAINT fk_session_template_kernel_groups_session_template_id FOREIGN KEY (session_template_id) REFERENCES public.session_templates(id) ON DELETE CASCADE,
    CONSTRAINT fk_session_template_kernel_groups_image_id_images FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE SET NULL,
    CONSTRAINT ck_session_template_kernel_groups_replica_count CHECK (replica_count >= 1),
    CONSTRAINT ck_session_template_kernel_groups_bootstrap_script_length CHECK (char_length(bootstrap_script) <= 65536)
);

CREATE INDEX ix_session_template_kernel_groups_image_id ON public.session_template_kernel_groups USING btree (image_id);

CREATE TABLE public.session_template_kernel_group_environ (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    kernel_group_id uuid NOT NULL,
    key character varying(256) NOT NULL,
    value text NOT NULL,
    CONSTRAINT pk_session_template_kernel_group_environ PRIMARY KEY (id),
    CONSTRAINT uq_session_template_kernel_group_environ_kernel_group_id UNIQUE (kernel_group_id, key),
    CONSTRAINT fk_session_template_kernel_group_environ_kernel_group_id FOREIGN KEY (kernel_group_id) REFERENCES public.session_template_kernel_groups(id) ON DELETE CASCADE,
    CONSTRAINT ck_session_template_kernel_group_environ_key CHECK (key::text ~ '^[A-Za-z_][A-Za-z0-9_]*$')
);

CREATE TABLE public.session_template_kernel_group_resource_slots (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    kernel_group_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    quantity numeric(24,6) NOT NULL,
    CONSTRAINT pk_session_template_kernel_group_resource_slots PRIMARY KEY (id),
    CONSTRAINT uq_session_template_kernel_group_resource_slots_kernel_group_id UNIQUE (kernel_group_id, resource_slot_type_id),
    CONSTRAINT fk_session_template_kernel_group_resource_slots_kernel_group_id FOREIGN KEY (kernel_group_id) REFERENCES public.session_template_kernel_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_session_template_kernel_group_resource_slots_slot_type_id FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT,
    CONSTRAINT ck_session_template_kernel_group_resource_slots_quantity CHECK (quantity >= 0)
);

CREATE INDEX ix_session_template_kernel_group_resource_slots_slot_type_id ON public.session_template_kernel_group_resource_slots USING btree (resource_slot_type_id);

CREATE TABLE public.session_template_kernel_group_vfolder_mounts (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    kernel_group_id uuid NOT NULL,
    vfolder_id uuid NOT NULL,
    subpath text NOT NULL,
    mount_destination text NOT NULL,
    mount_perm character varying(64),
    CONSTRAINT pk_session_template_kernel_group_vfolder_mounts PRIMARY KEY (id),
    CONSTRAINT uq_session_template_kernel_group_vfolder_mounts_kernel_group_id UNIQUE (kernel_group_id, mount_destination),
    CONSTRAINT fk_session_template_kernel_group_vfolder_mounts_kernel_group_id FOREIGN KEY (kernel_group_id) REFERENCES public.session_template_kernel_groups(id) ON DELETE CASCADE,
    CONSTRAINT fk_session_template_kernel_group_vfolder_mounts_vfolder_id FOREIGN KEY (vfolder_id) REFERENCES public.vfolders(id) ON DELETE CASCADE
);

CREATE INDEX ix_session_template_kernel_group_vfolder_mounts_vfolder_id ON public.session_template_kernel_group_vfolder_mounts USING btree (vfolder_id);

ALTER TABLE public.session_templates
    ADD COLUMN domain_id uuid,
    ADD COLUMN session_type character varying(64),
    ADD COLUMN cluster_mode character varying(16),
    ADD COLUMN tag character varying(64),
    ADD COLUMN resource_group_id uuid,
    ADD COLUMN state character varying(32),
    ADD COLUMN deleted_at timestamp with time zone,
    ADD COLUMN updated_at timestamp with time zone;

-- A size such as 4g or 512m in bytes; a plain number stays as it is.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.template_quantity(value text, label text) RETURNS numeric
LANGUAGE plpgsql AS $$
DECLARE
    m text[];
    unit integer;
BEGIN
    m := regexp_match(lower(trim(value)), '^([0-9]+(?:\.[0-9]+)?)\s*([kmgtpe]?)i?b?$');
    IF m IS NULL THEN
        RAISE EXCEPTION 'the template % has the value % that is not a quantity', label, value;
    END IF;
    unit := CASE m[2] WHEN 'k' THEN 1 WHEN 'm' THEN 2 WHEN 'g' THEN 3 WHEN 't' THEN 4 WHEN 'p' THEN 5 WHEN 'e' THEN 6 ELSE 0 END;
    RETURN m[1]::numeric * (1024::numeric ^ unit);
END
$$;
-- +goose StatementEnd

-- The kernel group of a task template document spec. A cluster template calls it for each node
-- with its own environ and mounts laid over the document of the task template.
-- +goose StatementBegin
CREATE FUNCTION pg_temp.add_template_group(template_id uuid, owner_id uuid, project uuid, group_role text, replicas integer,
    spec jsonb, extra_environ jsonb, extra_mounts jsonb) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE
    kernel jsonb := spec -> 'kernel';
    group_id uuid;
    image_name text := kernel ->> 'image';
    arch text := kernel ->> 'architecture';
    image_uuid uuid;
    git jsonb := CASE WHEN jsonb_typeof(kernel -> 'git') = 'object' THEN kernel -> 'git' END;
    run jsonb := CASE WHEN jsonb_typeof(kernel -> 'run') = 'object' THEN kernel -> 'run' END;
    bootstrap text := run ->> 'bootstrap';
    clone text;
    entry record;
    slot_type uuid;
    vfolder uuid;
    destination text;
    mount_name text;
    mount_sub text;
    mount_value text;
    encoded text;
    segment text;
    kept text[];
    escaped boolean;
    git_target text;
    label text;
BEGIN
    label := template_id::text || ' (name ' || COALESCE((SELECT st.name FROM public.session_templates st WHERE st.id = template_id), '-') || ')';
    IF jsonb_typeof(kernel) <> 'object' OR image_name IS NULL OR image_name = '' THEN
        RAISE EXCEPTION 'the template % has no kernel image', label;
    END IF;
    SELECT i.id INTO image_uuid FROM public.images i WHERE i.name = image_name AND (arch IS NULL OR i.architecture = arch) ORDER BY i.created_at, i.id LIMIT 1;
    IF image_uuid IS NULL THEN
        RAISE NOTICE 'the template % names the image % that does not exist: its image is cleared', label, image_name;
    END IF;

    IF git IS NOT NULL AND git ->> 'repository' IS NOT NULL THEN
        -- main decodes the base64 bootstrap when it adds the clone command.
        -- Python b64decode ignores white space and line breaks.
        encoded := regexp_replace(bootstrap, '\s', '', 'g');
        IF encoded ~ '^[A-Za-z0-9+/]+={0,2}$' AND length(encoded) % 4 = 0 THEN
            BEGIN
                bootstrap := convert_from(decode(encoded, 'base64'), 'UTF8');
            EXCEPTION WHEN others THEN
                NULL;
            END;
        END IF;
        git_target := COALESCE(NULLIF(git ->> 'dest_dir', ''), (regexp_match(git ->> 'repository', '[^/]*$'))[1]);
        clone := 'git clone ' || quote_literal(git ->> 'repository')
            || CASE WHEN NULLIF(git ->> 'branch', '') IS NOT NULL THEN ' -b ' || quote_literal(git ->> 'branch') ELSE '' END
            || ' ' || quote_literal(git_target);
        IF NULLIF(git ->> 'commit', '') IS NOT NULL THEN
            clone := E'CWD=$(pwd)\n' || clone || E'\ncd ' || quote_literal(git_target)
                || E'\ngit checkout ' || quote_literal(git ->> 'commit') || E'\ncd "$CWD"';
        END IF;
        IF jsonb_typeof(git -> 'credential') = 'object' THEN
            RAISE NOTICE 'the template % had git credentials: they are not carried over', label;
        END IF;
        bootstrap := clone || CASE WHEN bootstrap IS NOT NULL THEN E'\n' || bootstrap ELSE '' END;
    END IF;

    INSERT INTO public.session_template_kernel_groups (session_template_id, role, replica_count, image_id, shmem, startup_command, bootstrap_script)
    VALUES (template_id, group_role, greatest(replicas, 1), image_uuid,
        CASE WHEN spec -> 'resources' ? 'shmem' THEN pg_temp.template_quantity(spec -> 'resources' ->> 'shmem', label)::bigint END,
        run ->> 'startup_command', bootstrap)
    RETURNING id INTO group_id;

    FOR entry IN
        SELECT e.key, e.value FROM jsonb_each_text(COALESCE(CASE WHEN jsonb_typeof(kernel -> 'environ') = 'object' THEN kernel -> 'environ' END, '{}'::jsonb)
            || COALESCE(CASE WHEN jsonb_typeof(extra_environ) = 'object' THEN extra_environ END, '{}'::jsonb)) e
    LOOP
        IF entry.key !~ '^[A-Za-z_][A-Za-z0-9_]*$' THEN
            RAISE EXCEPTION 'the template % has the environment variable name %, which is not valid', label, entry.key;
        END IF;
        INSERT INTO public.session_template_kernel_group_environ (kernel_group_id, key, value) VALUES (group_id, entry.key, entry.value);
    END LOOP;

    IF jsonb_typeof(spec -> 'resources') = 'object' THEN
        FOR entry IN SELECT e.key, e.value FROM jsonb_each_text(spec -> 'resources') e WHERE e.key <> 'shmem' LOOP
            SELECT t.id INTO slot_type FROM public.resource_slot_types t WHERE t.slot_name = entry.key;
            IF slot_type IS NULL THEN
                RAISE NOTICE 'the template % requests the slot % that does not exist: it is left out', label, entry.key;
            ELSE
                INSERT INTO public.session_template_kernel_group_resource_slots (kernel_group_id, resource_slot_type_id, quantity)
                VALUES (group_id, slot_type, pg_temp.template_quantity(entry.value, label));
            END IF;
        END LOOP;
    END IF;

    FOR entry IN
        SELECT e.key, e.value FROM jsonb_each(COALESCE(CASE WHEN jsonb_typeof(spec -> 'mounts') = 'object' THEN spec -> 'mounts' END, '{}'::jsonb)
            || COALESCE(CASE WHEN jsonb_typeof(extra_mounts) = 'object' THEN extra_mounts END, '{}'::jsonb)) e
    LOOP
        -- The key is the folder name, with a subdirectory after the first slash. The subdirectory is
        -- normalized as main does; a mount whose path leaves the folder is left out.
        mount_name := split_part(entry.key, '/', 1);
        kept := '{}';
        escaped := false;
        IF strpos(entry.key, '/') > 0 THEN
            FOREACH segment IN ARRAY string_to_array(substr(entry.key, strpos(entry.key, '/') + 1), '/') LOOP
                IF segment = '' OR segment = '.' THEN
                    CONTINUE;
                ELSIF segment = '..' THEN
                    IF cardinality(kept) = 0 THEN
                        escaped := true;
                        EXIT;
                    END IF;
                    kept := kept[1:cardinality(kept) - 1];
                ELSE
                    kept := kept || segment;
                END IF;
            END LOOP;
        END IF;
        IF escaped THEN
            RAISE NOTICE 'the template % mounts % whose path leaves the folder: the mount is left out', label, entry.key;
            CONTINUE;
        END IF;
        mount_sub := CASE WHEN cardinality(kept) = 0 THEN '.' ELSE array_to_string(kept, '/') END;
        -- The folders the owner can reach, not purged: the projects the owner is in, the owner's
        -- own, and the ones shared and accepted (to the owner or to a project the owner is in).
        -- The order is the one of main: the project of the template, the owner, another project,
        -- a shared folder. main does not mount a folder in the trash, so it comes after the others.
        SELECT v.id INTO vfolder FROM public.vfolders v
        WHERE v.name = mount_name AND v.status NOT IN ('delete-ongoing', 'delete-complete', 'delete-error')
            AND (v."user" = owner_id
                OR EXISTS (
                    SELECT 1 FROM public.entity_memberships m
                    JOIN public.virtual_entities p ON p.id = m.virtual_entity_id AND p.entity_type = 'project' AND p.entity_id = v."group"
                    JOIN public.virtual_entities u ON u.id = m.member_entity_id AND u.entity_type = 'user' AND u.entity_id = owner_id)
                OR EXISTS (
                    SELECT 1 FROM public.entity_shares sh
                    WHERE sh.target_entity_type = 'vfolder' AND sh.target_entity_id = v.id
                        AND sh.status = 'accepted' AND (sh.expires_at IS NULL OR sh.expires_at > now())
                        AND ((sh.recipient_entity_type = 'user' AND sh.recipient_entity_id = owner_id)
                            OR (sh.recipient_entity_type = 'project' AND EXISTS (
                                SELECT 1 FROM public.entity_memberships m
                                JOIN public.virtual_entities p ON p.id = m.virtual_entity_id AND p.entity_type = 'project' AND p.entity_id = sh.recipient_entity_id
                                JOIN public.virtual_entities u ON u.id = m.member_entity_id AND u.entity_type = 'user' AND u.entity_id = owner_id)))))
        ORDER BY v.status = 'delete-pending', CASE
                WHEN v."group" IS NOT NULL AND v."group" IS NOT DISTINCT FROM project THEN 0
                WHEN v."user" = owner_id THEN 1
                WHEN v."group" IS NOT NULL THEN 2
                ELSE 3 END, v.created_at, v.id
        LIMIT 1;
        IF vfolder IS NULL THEN
            RAISE NOTICE 'the template % mounts the folder % that its owner cannot reach: the mount is left out', label, mount_name;
        ELSE
            mount_value := CASE WHEN jsonb_typeof(entry.value) = 'string' THEN entry.value #>> '{}' END;
            destination := CASE
                WHEN mount_value IS NULL OR mount_value = '' THEN '/home/work/' || mount_name
                WHEN left(mount_value, 1) = '/' THEN mount_value
                ELSE '/home/work/' || mount_value END;
            INSERT INTO public.session_template_kernel_group_vfolder_mounts (kernel_group_id, vfolder_id, subpath, mount_destination)
            VALUES (group_id, vfolder, mount_sub, destination)
            ON CONFLICT (kernel_group_id, mount_destination) DO NOTHING;
            IF NOT FOUND THEN
                RAISE NOTICE 'the template % mounts two folders at %: the mount of % is left out', label, destination, entry.key;
            END IF;
        END IF;
    END LOOP;

    FOR entry IN
        SELECT a.value #>> '{}' AS agent_name FROM jsonb_array_elements(COALESCE(CASE WHEN jsonb_typeof(spec -> 'agent_list') = 'array' THEN spec -> 'agent_list' END, '[]'::jsonb)) a
    LOOP
        INSERT INTO public.session_template_agent_relations (session_template_id, agent_id)
        SELECT template_id, ag.id FROM public.agents ag WHERE ag.name = entry.agent_name
        ON CONFLICT DO NOTHING;
        IF NOT FOUND THEN
            RAISE NOTICE 'the template % names the agent % that does not exist: it is left out', label, entry.agent_name;
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
    t record;
    doc jsonb;
    spec jsonb;
    node jsonb;
    node_task jsonb;
    kind text;
    new_name text;
    resource_group uuid;
    sgroup text;
    stype text;
BEGIN
    FOR t IN
        SELECT st.id, st.name, st.domain_name, st.group_id, st.user_uuid, st.type, st.is_active, st.template, st.created_at,
            d.id AS domain_uuid
        FROM public.session_templates st
        LEFT JOIN public.domains d ON d.name = st.domain_name
        ORDER BY st.created_at, st.id
    LOOP
        doc := t.template;
        spec := doc -> 'spec';
        IF t.domain_uuid IS NULL THEN
            RAISE EXCEPTION 'the template % (name %) belongs to the domain %, which does not exist', t.id, COALESCE(t.name, '-'), t.domain_name;
        END IF;
        IF jsonb_typeof(spec) IS DISTINCT FROM 'object' THEN
            RAISE EXCEPTION 'the template % (name %) has no spec', t.id, COALESCE(t.name, '-');
        END IF;
        new_name := COALESCE(t.name, doc #>> '{metadata,name}');
        IF new_name IS NULL OR new_name = '' OR char_length(new_name) > 128 THEN
            RAISE EXCEPTION 'the template % (name %) has no usable name', t.id, COALESCE(t.name, '-');
        END IF;
        stype := COALESCE(lower(spec ->> 'session_type'), 'interactive');
        IF stype NOT IN ('interactive', 'batch', 'inference', 'system') THEN
            RAISE EXCEPTION 'the template % (name %) has the session type %, which is not valid', t.id, COALESCE(t.name, '-'), stype;
        END IF;
        sgroup := spec ->> 'scaling_group';
        SELECT rg.id INTO resource_group FROM public.resource_groups rg WHERE rg.name = sgroup;
        IF sgroup IS NOT NULL AND resource_group IS NULL THEN
            RAISE NOTICE 'the template % (name %) names the resource group % that does not exist: it is cleared', t.id, COALESCE(t.name, '-'), sgroup;
        END IF;

        UPDATE public.session_templates st
        SET name = new_name,
            domain_id = t.domain_uuid,
            session_type = stype,
            cluster_mode = CASE WHEN t.type::text = 'CLUSTER' THEN replace(lower(COALESCE(doc ->> 'mode', 'single-node')), '_', '-') ELSE 'single-node' END,
            tag = COALESCE(doc #>> '{metadata,tag}', spec #>> '{kernel,tag}'),
            resource_group_id = resource_group,
            state = CASE WHEN COALESCE(t.is_active, false) THEN 'ready' ELSE 'deleted' END,
            deleted_at = CASE WHEN COALESCE(t.is_active, false) THEN NULL ELSE now() END,
            updated_at = t.created_at
        WHERE st.id = t.id;

        IF t.type::text = 'CLUSTER' THEN
            IF jsonb_typeof(spec -> 'nodes') IS DISTINCT FROM 'array' OR jsonb_array_length(spec -> 'nodes') = 0 THEN
                RAISE EXCEPTION 'the cluster template % (name %) has no nodes', t.id, COALESCE(t.name, '-');
            END IF;
            FOR node IN SELECT n FROM jsonb_array_elements(spec -> 'nodes') n LOOP
                SELECT x.template -> 'spec' INTO node_task FROM public.session_templates x WHERE x.id::text = node ->> 'session_template';
                IF node_task IS NULL THEN
                    RAISE EXCEPTION 'the cluster template % (name %) names the node template %, which does not exist', t.id, COALESCE(t.name, '-'), node ->> 'session_template';
                END IF;
                PERFORM pg_temp.add_template_group(t.id, t.user_uuid, t.group_id, COALESCE(node ->> 'role', 'main'),
                    COALESCE((node ->> 'replicas')::integer, 1), node_task, spec -> 'environ', spec -> 'mounts');
            END LOOP;
        ELSE
            PERFORM pg_temp.add_template_group(t.id, t.user_uuid, t.group_id, 'main', 1, spec, NULL, NULL);
        END IF;
    END LOOP;
END
$$;
-- +goose StatementEnd

DROP FUNCTION pg_temp.add_template_group(uuid, uuid, uuid, text, integer, jsonb, jsonb, jsonb);
DROP FUNCTION pg_temp.template_quantity(text, text);

ALTER TABLE public.session_templates
    DROP COLUMN domain_name,
    DROP COLUMN type,
    DROP COLUMN is_active,
    DROP COLUMN template,
    ALTER COLUMN name SET NOT NULL,
    ALTER COLUMN domain_id SET NOT NULL,
    ALTER COLUMN session_type SET NOT NULL,
    ALTER COLUMN cluster_mode SET NOT NULL,
    ALTER COLUMN state SET NOT NULL,
    ALTER COLUMN updated_at SET NOT NULL,
    ALTER COLUMN updated_at SET DEFAULT now(),
    ADD CONSTRAINT fk_session_templates_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_session_templates_resource_group_id_resource_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE SET NULL,
    ADD CONSTRAINT ck_session_templates_state CHECK (state IN ('ready', 'deleted')),
    ADD CONSTRAINT ck_session_templates_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL));

ALTER TABLE public.session_templates RENAME COLUMN group_id TO project_id;
ALTER TABLE public.session_templates RENAME COLUMN user_uuid TO user_id;
ALTER TABLE public.session_templates RENAME CONSTRAINT fk_session_templates_group_id_groups TO fk_session_templates_project_id_projects;
ALTER TABLE public.session_templates RENAME CONSTRAINT fk_session_templates_user_uuid_users TO fk_session_templates_user_id_users;

DROP TYPE public.templatetype;

DROP INDEX public.ix_session_templates_created_at;
DROP INDEX public.ix_session_templates_user_uuid;
CREATE INDEX ix_session_templates_user_id ON public.session_templates USING btree (user_id, created_at, id);
CREATE INDEX ix_session_templates_project_id ON public.session_templates USING btree (project_id, created_at, id);
CREATE INDEX ix_session_templates_created_at ON public.session_templates USING btree (created_at, id);
CREATE INDEX ix_session_templates_updated_at ON public.session_templates USING btree (updated_at, id);
CREATE INDEX ix_session_templates_name ON public.session_templates USING btree (name);

-- The template becomes an entity of the permission graph: its owner owns it, its project (when
-- it has one) owns it too, and both govern it.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'session_template', s.id FROM public.session_templates s
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false FROM public.virtual_entities ve WHERE ve.entity_type = 'session_template'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL FROM public.virtual_entities ve WHERE ve.entity_type = 'session_template'
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT scope.id, ve.id, false
FROM public.session_templates s
JOIN public.virtual_entities ve ON ve.entity_type = 'session_template' AND ve.entity_id = s.id
JOIN public.virtual_entities scope ON (scope.entity_type = 'user' AND scope.entity_id = s.user_id)
    OR (scope.entity_type = 'project' AND scope.entity_id = s.project_id)
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, scope.id, NULL
FROM public.session_templates s
JOIN public.virtual_entities ve ON ve.entity_type = 'session_template' AND ve.entity_id = s.id
JOIN public.virtual_entities scope ON (scope.entity_type = 'user' AND scope.entity_id = s.user_id)
    OR (scope.entity_type = 'project' AND scope.entity_id = s.project_id)
ON CONFLICT DO NOTHING;
