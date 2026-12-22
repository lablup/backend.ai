-- BEP-1104: a model deployment owns the deployment of the same id and keeps the inputs of each
-- model revision. A deployment revision is made from a model revision and may be deleted by the
-- revision history limit. This file also gives the type `model_deployment` to the seed presets
-- and to the roles made from them, as the seed files have it.

-- +goose Up

CREATE TABLE public.model_deployments (
    id uuid NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_model_deployments PRIMARY KEY (id),
    CONSTRAINT fk_model_deployments_id_deployments FOREIGN KEY (id)
        REFERENCES public.deployments(id) ON DELETE CASCADE
);

CREATE TABLE public.model_revisions (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    model_deployment_id uuid NOT NULL,
    revision_number integer NOT NULL,
    deployment_revision_id uuid,
    image_id uuid,
    cluster_mode character varying(16) DEFAULT 'single-node' NOT NULL,
    cluster_size integer DEFAULT 1 NOT NULL,
    resource_opts jsonb DEFAULT '{}'::jsonb NOT NULL,
    environ jsonb DEFAULT '{}'::jsonb NOT NULL,
    model_vfolder_id uuid,
    model_mount_destination character varying(1024) DEFAULT '/models' NOT NULL,
    model_mount_subpath character varying(1024),
    model_mount_permission character varying(8) DEFAULT 'ro' NOT NULL,
    runtime_variant_id uuid,
    model_definition_path character varying(128),
    model_definition_override jsonb,
    revision_preset_id uuid,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_model_revisions PRIMARY KEY (id),
    CONSTRAINT uq_model_revisions_model_deployment_id_revision_number UNIQUE (model_deployment_id, revision_number),
    CONSTRAINT uq_model_revisions_deployment_revision_id UNIQUE (deployment_revision_id),
    CONSTRAINT fk_model_revisions_model_deployment_id_model_deployments FOREIGN KEY (model_deployment_id)
        REFERENCES public.model_deployments(id) ON DELETE CASCADE,
    CONSTRAINT fk_model_revisions_deployment_revision_id_deployment_revisions FOREIGN KEY (deployment_revision_id)
        REFERENCES public.deployment_revisions(id) ON DELETE SET NULL,
    CONSTRAINT fk_model_revisions_image_id_images FOREIGN KEY (image_id)
        REFERENCES public.images(id) ON DELETE SET NULL,
    CONSTRAINT fk_model_revisions_model_vfolder_id_vfolders FOREIGN KEY (model_vfolder_id)
        REFERENCES public.vfolders(id) ON DELETE SET NULL,
    CONSTRAINT fk_model_revisions_runtime_variant_id_runtime_variants FOREIGN KEY (runtime_variant_id)
        REFERENCES public.runtime_variants(id) ON DELETE RESTRICT,
    CONSTRAINT fk_model_revisions_revision_preset_id FOREIGN KEY (revision_preset_id)
        REFERENCES public.deployment_revision_presets(id) ON DELETE SET NULL,
    CONSTRAINT ck_model_revisions_revision_number CHECK (revision_number >= 1),
    CONSTRAINT ck_model_revisions_cluster_mode CHECK (cluster_mode IN ('single-node', 'multi-node')),
    CONSTRAINT ck_model_revisions_cluster_size CHECK (cluster_size >= 1),
    CONSTRAINT ck_model_revisions_model_mount_permission CHECK (model_mount_permission IN ('ro', 'rw', 'wd'))
);

CREATE INDEX ix_model_revisions_image_id ON public.model_revisions USING btree (image_id);
CREATE INDEX ix_model_revisions_model_vfolder_id ON public.model_revisions USING btree (model_vfolder_id);
CREATE INDEX ix_model_revisions_runtime_variant_id ON public.model_revisions USING btree (runtime_variant_id);
CREATE INDEX ix_model_revisions_revision_preset_id ON public.model_revisions USING btree (revision_preset_id);

CREATE TABLE public.model_revision_resource_slots (
    model_revision_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    quantity numeric(24,6) NOT NULL,
    CONSTRAINT pk_model_revision_resource_slots PRIMARY KEY (model_revision_id, resource_slot_type_id),
    CONSTRAINT fk_model_revision_resource_slots_model_revision_id FOREIGN KEY (model_revision_id)
        REFERENCES public.model_revisions(id) ON DELETE CASCADE,
    CONSTRAINT fk_model_revision_resource_slots_slot_type_id FOREIGN KEY (resource_slot_type_id)
        REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_model_revision_resource_slots_slot_type_id ON public.model_revision_resource_slots USING btree (resource_slot_type_id);

-- The extra mounts of a model revision. The model vfolder is in model_revisions.
CREATE TABLE public.model_revision_mounts (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    model_revision_id uuid NOT NULL,
    vfolder_id uuid,
    mount_destination character varying(1024),
    mount_permission character varying(8) NOT NULL,
    subpath character varying(1024),
    CONSTRAINT pk_model_revision_mounts PRIMARY KEY (id),
    CONSTRAINT fk_model_revision_mounts_model_revision_id FOREIGN KEY (model_revision_id)
        REFERENCES public.model_revisions(id) ON DELETE CASCADE,
    CONSTRAINT fk_model_revision_mounts_vfolder_id_vfolders FOREIGN KEY (vfolder_id)
        REFERENCES public.vfolders(id) ON DELETE SET NULL,
    CONSTRAINT ck_model_revision_mounts_mount_permission CHECK (mount_permission IN ('ro', 'rw', 'wd'))
);

CREATE INDEX ix_model_revision_mounts_model_revision_id ON public.model_revision_mounts USING btree (model_revision_id);
CREATE INDEX ix_model_revision_mounts_vfolder_id ON public.model_revision_mounts USING btree (vfolder_id);

CREATE TABLE public.model_revision_preset_values (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    model_revision_id uuid NOT NULL,
    runtime_variant_preset_id uuid,
    preset_target character varying(16) NOT NULL,
    value_type character varying(16) NOT NULL,
    key character varying(256) NOT NULL,
    value text NOT NULL,
    CONSTRAINT pk_model_revision_preset_values PRIMARY KEY (id),
    CONSTRAINT uq_model_revision_preset_values_preset UNIQUE (model_revision_id, runtime_variant_preset_id),
    CONSTRAINT fk_model_revision_preset_values_model_revision_id FOREIGN KEY (model_revision_id)
        REFERENCES public.model_revisions(id) ON DELETE CASCADE,
    CONSTRAINT fk_model_revision_preset_values_preset_id FOREIGN KEY (runtime_variant_preset_id)
        REFERENCES public.runtime_variant_presets(id) ON DELETE SET NULL
);

CREATE INDEX ix_model_revision_preset_values_preset_id ON public.model_revision_preset_values USING btree (runtime_variant_preset_id);

-- The bits of the seed presets domain_admin, project_admin, user_owner and project_member. A
-- preset and a role that gain a row get a new `updated_at`.
WITH added AS (
    INSERT INTO public.role_permission_presets (role_preset_id, entity_type, permission)
    SELECT rp.id, 'model_deployment', b.bit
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
    SELECT r.id, 'model_deployment', b.bit, true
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
