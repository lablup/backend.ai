-- BEP-1106: the tables of a recipe, and the permission type `recipe` of an existing
-- installation. A recipe has the scope public, project (`project_id`) or user (`user_id`), and
-- `creator_id` is the user that made it. The settings are JSONB with no id of another entity:
-- recipe_references holds those, and a row whose reference column is empty names an entity
-- that was deleted. A row of the kind input_vfolder with no vfolder is an input with no default.

-- +goose Up

CREATE TABLE public.recipes (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(128) NOT NULL,
    description text,
    kind character varying(32) NOT NULL,
    scope_type character varying(16) NOT NULL,
    project_id uuid,
    user_id uuid,
    creator_id uuid,
    current_revision_id uuid,
    state character varying(32) DEFAULT 'ready' NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    deleted_at timestamp with time zone,
    CONSTRAINT pk_recipes PRIMARY KEY (id),
    CONSTRAINT fk_recipes_project_id_projects FOREIGN KEY (project_id)
        REFERENCES public.projects(id) ON DELETE RESTRICT,
    CONSTRAINT fk_recipes_user_id_users FOREIGN KEY (user_id)
        REFERENCES public.users(id) ON DELETE RESTRICT,
    CONSTRAINT fk_recipes_creator_id_users FOREIGN KEY (creator_id)
        REFERENCES public.users(id) ON DELETE SET NULL,
    CONSTRAINT ck_recipes_kind CHECK (kind IN ('session', 'deployment', 'model_deployment')),
    CONSTRAINT ck_recipes_scope_type CHECK (scope_type IN ('public', 'project', 'user')),
    CONSTRAINT ck_recipes_project_id CHECK ((scope_type = 'project') = (project_id IS NOT NULL)),
    CONSTRAINT ck_recipes_user_id CHECK ((scope_type = 'user') = (user_id IS NOT NULL)),
    CONSTRAINT ck_recipes_state CHECK (state IN ('ready', 'deleted')),
    CONSTRAINT ck_recipes_deleted_at CHECK ((state = 'ready') = (deleted_at IS NULL))
);

-- A recipe that is not deleted has a name of its own in its scope.
CREATE UNIQUE INDEX uq_recipes_public_name ON public.recipes USING btree (name)
    WHERE scope_type = 'public' AND state = 'ready';
CREATE UNIQUE INDEX uq_recipes_project_name ON public.recipes USING btree (project_id, name)
    WHERE scope_type = 'project' AND state = 'ready';
CREATE UNIQUE INDEX uq_recipes_user_name ON public.recipes USING btree (user_id, name)
    WHERE scope_type = 'user' AND state = 'ready';

CREATE INDEX ix_recipes_project_id ON public.recipes USING btree (project_id, created_at, id);
CREATE INDEX ix_recipes_user_id ON public.recipes USING btree (user_id, created_at, id);
CREATE INDEX ix_recipes_creator_id ON public.recipes USING btree (creator_id);
CREATE INDEX ix_recipes_current_revision_id ON public.recipes USING btree (current_revision_id);
CREATE INDEX ix_recipes_created_at ON public.recipes USING btree (created_at, id);
CREATE INDEX ix_recipes_updated_at ON public.recipes USING btree (updated_at, id);
CREATE INDEX ix_recipes_name ON public.recipes USING btree (name, id);

CREATE TABLE public.recipe_revisions (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    recipe_id uuid NOT NULL,
    number integer NOT NULL,
    common_settings jsonb DEFAULT '{}' NOT NULL,
    inputs jsonb DEFAULT '[]' NOT NULL,
    model_info jsonb,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_recipe_revisions PRIMARY KEY (id),
    CONSTRAINT uq_recipe_revisions_recipe_id_number UNIQUE (recipe_id, number),
    CONSTRAINT uq_recipe_revisions_id_recipe_id UNIQUE (id, recipe_id),
    CONSTRAINT fk_recipe_revisions_recipe_id_recipes FOREIGN KEY (recipe_id)
        REFERENCES public.recipes(id) ON DELETE CASCADE,
    CONSTRAINT ck_recipe_revisions_number CHECK (number >= 1),
    CONSTRAINT ck_recipe_revisions_common_settings_object CHECK (jsonb_typeof(common_settings) = 'object'),
    CONSTRAINT ck_recipe_revisions_inputs_array CHECK (jsonb_typeof(inputs) = 'array'),
    CONSTRAINT ck_recipe_revisions_model_info_object CHECK (jsonb_typeof(model_info) = 'object')
);

-- The current revision is a revision of the same recipe.
ALTER TABLE public.recipes ADD CONSTRAINT fk_recipes_current_revision_id_recipe_revisions
    FOREIGN KEY (current_revision_id, id) REFERENCES public.recipe_revisions(id, recipe_id);

CREATE TABLE public.recipe_configurations (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    revision_id uuid NOT NULL,
    name character varying(128) NOT NULL,
    rank integer NOT NULL,
    settings jsonb DEFAULT '{}' NOT NULL,
    device_condition character varying(16) NOT NULL,
    min_device_memory bigint,
    CONSTRAINT pk_recipe_configurations PRIMARY KEY (id),
    CONSTRAINT uq_recipe_configurations_revision_id_name UNIQUE (revision_id, name),
    CONSTRAINT uq_recipe_configurations_revision_id_rank UNIQUE (revision_id, rank),
    CONSTRAINT uq_recipe_configurations_id_revision_id UNIQUE (id, revision_id),
    CONSTRAINT fk_recipe_configurations_revision_id_recipe_revisions FOREIGN KEY (revision_id)
        REFERENCES public.recipe_revisions(id) ON DELETE CASCADE,
    CONSTRAINT ck_recipe_configurations_settings_object CHECK (jsonb_typeof(settings) = 'object'),
    CONSTRAINT ck_recipe_configurations_device_condition CHECK (device_condition IN ('specified', 'generic', 'cpu')),
    CONSTRAINT ck_recipe_configurations_min_device_memory
        CHECK ((device_condition = 'generic') = (min_device_memory IS NOT NULL) AND min_device_memory > 0)
);

-- A support with no configuration is "unsupported": the revision does not run on the device.
-- A support of a configuration with no device model is that of a CPU configuration.
CREATE TABLE public.recipe_device_supports (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    revision_id uuid NOT NULL,
    configuration_id uuid,
    device_model_id uuid,
    status character varying(16) DEFAULT 'unverified' NOT NULL,
    reason text,
    verified_by uuid,
    verified_at timestamp with time zone,
    CONSTRAINT pk_recipe_device_supports PRIMARY KEY (id),
    CONSTRAINT fk_recipe_device_supports_revision_id_recipe_revisions FOREIGN KEY (revision_id)
        REFERENCES public.recipe_revisions(id) ON DELETE CASCADE,
    CONSTRAINT fk_recipe_device_supports_configuration_id_revision_id FOREIGN KEY (configuration_id, revision_id)
        REFERENCES public.recipe_configurations(id, revision_id) ON DELETE CASCADE,
    CONSTRAINT fk_recipe_device_supports_device_model_id_device_models FOREIGN KEY (device_model_id)
        REFERENCES public.device_models(id) ON DELETE CASCADE,
    CONSTRAINT fk_recipe_device_supports_verified_by_users FOREIGN KEY (verified_by)
        REFERENCES public.users(id) ON DELETE SET NULL,
    CONSTRAINT ck_recipe_device_supports_status CHECK (status IN ('unverified', 'verified', 'unsupported')),
    CONSTRAINT ck_recipe_device_supports_unsupported CHECK ((status = 'unsupported') = (configuration_id IS NULL)),
    CONSTRAINT ck_recipe_device_supports_unsupported_device
        CHECK (status <> 'unsupported' OR (device_model_id IS NOT NULL AND COALESCE(reason, '') <> '')),
    CONSTRAINT ck_recipe_device_supports_verified_at CHECK ((status = 'verified') = (verified_at IS NOT NULL)),
    CONSTRAINT ck_recipe_device_supports_verified_by CHECK (verified_by IS NULL OR status = 'verified')
);

CREATE UNIQUE INDEX uq_recipe_device_supports_configuration_device ON public.recipe_device_supports
    USING btree (configuration_id, device_model_id) NULLS NOT DISTINCT WHERE configuration_id IS NOT NULL;
CREATE UNIQUE INDEX uq_recipe_device_supports_unsupported_device ON public.recipe_device_supports
    USING btree (revision_id, device_model_id) WHERE configuration_id IS NULL;
CREATE INDEX ix_recipe_device_supports_revision_id ON public.recipe_device_supports USING btree (revision_id);
CREATE INDEX ix_recipe_device_supports_device_model_id ON public.recipe_device_supports USING btree (device_model_id);
CREATE INDEX ix_recipe_device_supports_verified_by ON public.recipe_device_supports USING btree (verified_by);

-- An entity the settings of a revision refer to. `configuration_id` is empty for the common
-- settings, and `location` is the place in the settings.
CREATE TABLE public.recipe_references (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    revision_id uuid NOT NULL,
    configuration_id uuid,
    location text NOT NULL,
    kind character varying(32) NOT NULL,
    image_id uuid,
    runtime_variant_id uuid,
    runtime_variant_preset_id uuid,
    vfolder_id uuid,
    CONSTRAINT pk_recipe_references PRIMARY KEY (id),
    CONSTRAINT uq_recipe_references_revision_id_location UNIQUE NULLS NOT DISTINCT (revision_id, configuration_id, location),
    CONSTRAINT fk_recipe_references_revision_id_recipe_revisions FOREIGN KEY (revision_id)
        REFERENCES public.recipe_revisions(id) ON DELETE CASCADE,
    CONSTRAINT fk_recipe_references_configuration_id_revision_id FOREIGN KEY (configuration_id, revision_id)
        REFERENCES public.recipe_configurations(id, revision_id) ON DELETE CASCADE,
    CONSTRAINT fk_recipe_references_image_id_images FOREIGN KEY (image_id)
        REFERENCES public.images(id) ON DELETE SET NULL,
    CONSTRAINT fk_recipe_references_runtime_variant_id_runtime_variants FOREIGN KEY (runtime_variant_id)
        REFERENCES public.runtime_variants(id) ON DELETE SET NULL,
    CONSTRAINT fk_recipe_references_runtime_variant_preset_id FOREIGN KEY (runtime_variant_preset_id)
        REFERENCES public.runtime_variant_presets(id) ON DELETE SET NULL,
    CONSTRAINT fk_recipe_references_vfolder_id_vfolders FOREIGN KEY (vfolder_id)
        REFERENCES public.vfolders(id) ON DELETE SET NULL,
    CONSTRAINT ck_recipe_references_kind
        CHECK (kind IN ('image', 'runtime_variant', 'runtime_variant_preset', 'input_vfolder')),
    CONSTRAINT ck_recipe_references_target CHECK (
        (image_id IS NULL OR kind = 'image')
        AND (runtime_variant_id IS NULL OR kind = 'runtime_variant')
        AND (runtime_variant_preset_id IS NULL OR kind = 'runtime_variant_preset')
        AND (vfolder_id IS NULL OR kind = 'input_vfolder'))
);

CREATE INDEX ix_recipe_references_configuration_id ON public.recipe_references USING btree (configuration_id);
CREATE INDEX ix_recipe_references_image_id ON public.recipe_references USING btree (image_id);
CREATE INDEX ix_recipe_references_runtime_variant_id ON public.recipe_references USING btree (runtime_variant_id);
CREATE INDEX ix_recipe_references_runtime_variant_preset_id ON public.recipe_references USING btree (runtime_variant_preset_id);
CREATE INDEX ix_recipe_references_vfolder_id ON public.recipe_references USING btree (vfolder_id);

-- The bits of the permission type `recipe` for the seed presets and the roles made from them,
-- as the seed files have it: all five for domain_admin, project_admin and user_owner, READ for
-- project_member and public_member. A preset and a role that gain a row get a new `updated_at`.
WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT rp.id, 'recipe', b.bit
    FROM public.role_presets AS rp
    CROSS JOIN (VALUES (1), (2), (4), (8), (16)) AS b(bit)
    WHERE (rp.scope_id IS NULL
            AND ((rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'), ('user_owner', 'user'))
                 OR ((rp.name, rp.scope_type) = ('project_member', 'project') AND b.bit = 1)))
       OR (rp.name = 'public_member' AND rp.scope_type = 'global' AND b.bit = 1
            AND rp.scope_id IN (SELECT ge.id FROM public.global_entities AS ge WHERE ge.name = 'public'))
    ON CONFLICT (role_preset_id, entity_type, permission) DO NOTHING
    RETURNING role_preset_id
)
UPDATE public.role_presets SET updated_at = now() WHERE id IN (SELECT role_preset_id FROM added);

WITH added AS (
    INSERT INTO public.permissions (role_id, entity_type, permission, all_fields)
    SELECT r.id, 'recipe', b.bit, true
    FROM public.roles AS r
    JOIN public.role_presets AS rp ON rp.id = r.role_preset_id
    CROSS JOIN (VALUES (1), (2), (4), (8), (16)) AS b(bit)
    WHERE (rp.scope_id IS NULL
            AND ((rp.name, rp.scope_type) IN (('domain_admin', 'domain'), ('project_admin', 'project'), ('user_owner', 'user'))
                 OR ((rp.name, rp.scope_type) = ('project_member', 'project') AND b.bit = 1)))
       OR (rp.name = 'public_member' AND rp.scope_type = 'global' AND b.bit = 1
            AND rp.scope_id IN (SELECT ge.id FROM public.global_entities AS ge WHERE ge.name = 'public'))
    ON CONFLICT (role_id, entity_type, permission) DO NOTHING
    RETURNING role_id
)
UPDATE public.roles SET updated_at = now() WHERE id IN (SELECT role_id FROM added);
