-- BEP-1104: a deployment group holds the components of one service and the order between them.
-- This file also gives the type `deployment_group` to the seed presets and to the roles made from
-- them, as the seed files have it.

-- +goose Up

CREATE TABLE public.deployment_groups (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    project_id uuid NOT NULL,
    owner_id uuid NOT NULL,
    creator_id uuid,
    name character varying(64) NOT NULL,
    state character varying(16) NOT NULL,
    desired_state character varying(16) DEFAULT 'ready' NOT NULL,
    dependency_timeout_seconds integer DEFAULT 7200 NOT NULL,
    state_changed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    terminated_at timestamp with time zone,
    CONSTRAINT pk_deployment_groups PRIMARY KEY (id),
    CONSTRAINT uq_deployment_groups_project_id_name UNIQUE (project_id, name),
    CONSTRAINT fk_deployment_groups_project_id_projects FOREIGN KEY (project_id)
        REFERENCES public.projects(id) ON DELETE RESTRICT,
    CONSTRAINT fk_deployment_groups_owner_id_users FOREIGN KEY (owner_id)
        REFERENCES public.users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_deployment_groups_creator_id_users FOREIGN KEY (creator_id)
        REFERENCES public.users(id) ON DELETE SET NULL,
    CONSTRAINT ck_deployment_groups_state CHECK (state IN ('creating', 'ready', 'failed', 'terminating', 'terminated')),
    CONSTRAINT ck_deployment_groups_desired_state CHECK (desired_state IN ('ready', 'terminated')),
    CONSTRAINT ck_deployment_groups_dependency_timeout_seconds CHECK (dependency_timeout_seconds > 0),
    CONSTRAINT ck_deployment_groups_terminated_at CHECK ((state = 'terminated') = (terminated_at IS NOT NULL))
);

CREATE INDEX ix_deployment_groups_created_at ON public.deployment_groups USING btree (created_at, id);
CREATE INDEX ix_deployment_groups_owner_id ON public.deployment_groups USING btree (owner_id);
CREATE INDEX ix_deployment_groups_creator_id ON public.deployment_groups USING btree (creator_id);
CREATE INDEX ix_deployment_groups_not_terminated ON public.deployment_groups USING btree (state, id) WHERE state <> 'terminated';

CREATE TABLE public.deployment_group_components (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    deployment_group_id uuid NOT NULL,
    name character varying(63) NOT NULL,
    kind character varying(16) NOT NULL,
    -- The id is chosen before the deployment is created, so it has no foreign key.
    deployment_id uuid NOT NULL,
    spec jsonb NOT NULL,
    state character varying(16) NOT NULL,
    state_changed_at timestamp with time zone DEFAULT now() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_deployment_group_components PRIMARY KEY (id),
    CONSTRAINT uq_deployment_group_components_deployment_group_id_name UNIQUE (deployment_group_id, name),
    CONSTRAINT uq_deployment_group_components_deployment_id UNIQUE (deployment_id),
    CONSTRAINT fk_deployment_group_components_deployment_group_id FOREIGN KEY (deployment_group_id)
        REFERENCES public.deployment_groups(id) ON DELETE CASCADE,
    CONSTRAINT ck_deployment_group_components_name CHECK (name ~ '^[a-z0-9-]+$'),
    CONSTRAINT ck_deployment_group_components_kind CHECK (kind IN ('deployment', 'model_deployment')),
    CONSTRAINT ck_deployment_group_components_state CHECK (state IN ('waiting', 'created', 'failed', 'terminating', 'terminated'))
);

CREATE TABLE public.deployment_group_dependencies (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    component_id uuid NOT NULL,
    depends_on_component_id uuid NOT NULL,
    access_token_id uuid,
    token text,
    CONSTRAINT pk_deployment_group_dependencies PRIMARY KEY (id),
    CONSTRAINT uq_deployment_group_dependencies_component_id_depends_on UNIQUE (component_id, depends_on_component_id),
    CONSTRAINT uq_deployment_group_dependencies_access_token_id UNIQUE (access_token_id),
    CONSTRAINT fk_deployment_group_dependencies_component_id FOREIGN KEY (component_id)
        REFERENCES public.deployment_group_components(id) ON DELETE CASCADE,
    -- A component that another depends on is not deleted. The check is at the commit: the delete
    -- of a group removes both components and their dependencies by cascade, and an immediate
    -- check could run before the dependency of the other component is gone.
    CONSTRAINT fk_deployment_group_dependencies_depends_on_component_id FOREIGN KEY (depends_on_component_id)
        REFERENCES public.deployment_group_components(id) DEFERRABLE INITIALLY DEFERRED,
    CONSTRAINT fk_deployment_group_dependencies_access_token_id FOREIGN KEY (access_token_id)
        REFERENCES public.deployment_access_tokens(id) ON DELETE SET NULL,
    CONSTRAINT ck_deployment_group_dependencies_self CHECK (component_id <> depends_on_component_id)
);

CREATE INDEX ix_deployment_group_dependencies_depends_on_component_id ON public.deployment_group_dependencies USING btree (depends_on_component_id);

-- The group that issued the token; its delete removes the token.
ALTER TABLE public.deployment_access_tokens ADD COLUMN deployment_group_id uuid;
ALTER TABLE public.deployment_access_tokens ADD CONSTRAINT fk_deployment_access_tokens_deployment_group_id
    FOREIGN KEY (deployment_group_id) REFERENCES public.deployment_groups(id) ON DELETE CASCADE;
CREATE INDEX ix_deployment_access_tokens_deployment_group_id ON public.deployment_access_tokens USING btree (deployment_group_id)
    WHERE deployment_group_id IS NOT NULL;

-- The bits of the seed presets domain_admin, project_admin, user_owner and project_member. A
-- preset and a role that gain a row get a new `updated_at`.
WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT rp.id, 'deployment_group', b.bit
    FROM public.role_presets AS rp
    CROSS JOIN (VALUES (1), (2), (4), (8), (16)) AS b(bit)
    WHERE rp.scope_id IS NULL
      AND ((rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'), ('user_owner', 'user'))
           OR ((rp.name, rp.scope_type) = ('project_member', 'project') AND b.bit = 4))
    ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added);

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT r.id, 'deployment_group', b.bit, true
    FROM public.roles AS r
    JOIN public.role_presets AS rp ON rp.id = r.role_preset_id
    CROSS JOIN (VALUES (1), (2), (4), (8), (16)) AS b(bit)
    WHERE rp.scope_id IS NULL
      AND ((rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'), ('user_owner', 'user'))
           OR ((rp.name, rp.scope_type) = ('project_member', 'project') AND b.bit = 4))
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);
