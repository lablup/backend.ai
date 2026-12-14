-- The persistent network gets a lifecycle and a project foreign key, and what the driver returned
-- moves to the observation table. The session group gives up its domain column and gets updated_at.

-- +goose Up

-- A network that has no project may still have a real network behind it: stop and name it.
-- Two networks of one reference name cannot be one runtime object each.
-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT n.id, n.name, n.ref_name INTO bad
    FROM public.networks n
    WHERE NOT EXISTS (SELECT 1 FROM public.projects p WHERE p.id = n.project)
    ORDER BY n.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the network % (name %, reference name %) has no project: remove the network from its driver, then delete the row', bad.id, bad.name, bad.ref_name;
    END IF;

    SELECT n.id, n.ref_name INTO bad
    FROM public.networks n
    WHERE EXISTS (SELECT 1 FROM public.networks o WHERE o.ref_name = n.ref_name AND o.id <> n.id)
    ORDER BY n.ref_name, n.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the networks share the reference name % (for example %)', bad.ref_name, bad.id;
    END IF;
END
$$;
-- +goose StatementEnd

-- The reference name and the options the driver returned.
INSERT INTO public.runtime_objects (external_kind, external_id, target_type, target_id, observed_state, observed_at, observed)
SELECT 'network', n.ref_name, 'network', n.id, NULL, NULL, n.options
FROM public.networks n;

-- A network that existed is ready. The creation time is the last time its state is known to have changed.
ALTER TABLE public.networks
    ADD COLUMN desired_state character varying(32),
    ADD COLUMN state character varying(32) DEFAULT 'ready' NOT NULL,
    ADD COLUMN state_changed_at timestamp with time zone,
    DROP COLUMN ref_name,
    DROP COLUMN options,
    DROP COLUMN domain_name;

UPDATE public.networks SET state_changed_at = created_at;

ALTER TABLE public.networks RENAME COLUMN project TO project_id;

ALTER TABLE public.networks
    ALTER COLUMN state DROP DEFAULT,
    ALTER COLUMN state_changed_at SET NOT NULL,
    ADD CONSTRAINT fk_networks_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_networks_desired_state CHECK (desired_state = 'purged'),
    ADD CONSTRAINT ck_networks_state CHECK (state IN ('creating', 'ready', 'failed', 'purging')),
    ADD CONSTRAINT ck_networks_purging_requested CHECK (state <> 'purging' OR desired_state IS NOT NULL);

CREATE INDEX ix_networks_project_id ON public.networks USING btree (project_id, created_at, id);
CREATE INDEX ix_networks_created_at ON public.networks USING btree (created_at, id);
CREATE INDEX ix_networks_updated_at ON public.networks USING btree (updated_at, id);
CREATE INDEX ix_networks_requested ON public.networks USING btree (id) WHERE desired_state IS NOT NULL;
CREATE INDEX ix_networks_creating ON public.networks USING btree (state_changed_at) WHERE state = 'creating';

-- The network becomes an entity of the permission graph that its project owns and governs.
INSERT INTO public.virtual_entities (entity_type, entity_id)
SELECT 'network', n.id
FROM public.networks n
ON CONFLICT (entity_type, entity_id) DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT ve.id, ve.id, false
FROM public.virtual_entities ve
WHERE ve.entity_type = 'network'
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, ve.id, NULL
FROM public.virtual_entities ve
WHERE ve.entity_type = 'network'
ON CONFLICT DO NOTHING;

INSERT INTO public.entity_memberships (virtual_entity_id, member_entity_id, capped)
SELECT scope.id, ve.id, false
FROM public.networks n
JOIN public.virtual_entities ve ON ve.entity_type = 'network' AND ve.entity_id = n.id
JOIN public.virtual_entities scope ON scope.entity_type = 'project' AND scope.entity_id = n.project_id
ON CONFLICT (virtual_entity_id, member_entity_id) DO NOTHING;

INSERT INTO public.scope_bindings (virtual_entity_id, scope_entity_id, permission_cap)
SELECT ve.id, scope.id, NULL
FROM public.networks n
JOIN public.virtual_entities ve ON ve.entity_type = 'network' AND ve.entity_id = n.id
JOIN public.virtual_entities scope ON scope.entity_type = 'project' AND scope.entity_id = n.project_id
ON CONFLICT DO NOTHING;

-- The domain of a session group is the domain of its project.
-- +goose StatementBegin
DO $$
DECLARE
    bad record;
BEGIN
    SELECT sg.id, sg.project_id INTO bad
    FROM public.session_groups sg
    JOIN public.projects p ON p.id = sg.project_id
    JOIN public.domains d ON d.name = p.domain_name
    WHERE d.id <> sg.domain_id
    ORDER BY sg.id
    LIMIT 1;
    IF FOUND THEN
        RAISE EXCEPTION 'the session group % has a domain other than the domain of its project %', bad.id, bad.project_id;
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE public.session_groups
    DROP COLUMN domain_id,
    DROP CONSTRAINT fk_session_groups_project_id_groups,
    ADD COLUMN updated_at timestamp with time zone DEFAULT now() NOT NULL,
    ADD CONSTRAINT fk_session_groups_project_id_projects FOREIGN KEY (project_id) REFERENCES public.projects(id) ON DELETE RESTRICT,
    ADD CONSTRAINT ck_session_groups_placement_direction CHECK (placement_direction IN ('spread', 'pack', 'none')),
    ADD CONSTRAINT ck_session_groups_placement_enforcement CHECK (placement_enforcement IN ('preferred', 'strict'));

UPDATE public.session_groups SET updated_at = created_at;

CREATE INDEX ix_session_groups_project_id ON public.session_groups USING btree (project_id, created_at, id);
CREATE INDEX ix_session_groups_owner_user_id ON public.session_groups USING btree (owner_user_id);
CREATE INDEX ix_session_groups_created_at ON public.session_groups USING btree (created_at, id);
CREATE INDEX ix_session_groups_updated_at ON public.session_groups USING btree (updated_at, id);
CREATE INDEX ix_session_groups_deleted_at ON public.session_groups USING btree (deleted_at) WHERE deleted_at IS NOT NULL;
