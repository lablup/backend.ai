-- Gives a database that alembic built the constraint, index and column names and the column types of
-- 0001: it drops what 0001 does not have and renames or adds what it has. On a database built from
-- 0001 it changes nothing.

-- +goose Up

ALTER TABLE public.sessions DROP CONSTRAINT IF EXISTS fk_sessions_scaling_group_scaling_groups;
ALTER TABLE public.sessions DROP CONSTRAINT IF EXISTS fk_sessions_scaling_group_name_scaling_groups;
ALTER TABLE public.sessions ADD CONSTRAINT fk_sessions_scaling_group_name_scaling_groups FOREIGN KEY (scaling_group_name) REFERENCES public.scaling_groups(name);

-- The scaling group name column of endpoints stays in alembic after the resource group column
-- replaced it. Dropping the column drops its foreign key.
ALTER TABLE public.endpoints DROP COLUMN IF EXISTS scaling_group;
DROP INDEX IF EXISTS public.ix_endpoints_unique_name_when_not_destroyed;
DROP INDEX IF EXISTS public.ix_endpoints_unique_name_when_active;

ALTER TABLE public.prometheus_query_presets DROP CONSTRAINT IF EXISTS fk_prometheus_query_presets_category_id;
ALTER TABLE public.prometheus_query_presets DROP CONSTRAINT IF EXISTS fk_prometheus_query_presets_category_id_prometheus_quer_8a51;
ALTER TABLE public.prometheus_query_presets ADD CONSTRAINT fk_prometheus_query_presets_category_id_prometheus_quer_8a51 FOREIGN KEY (category_id) REFERENCES public.prometheus_query_preset_categories(id) ON DELETE SET NULL;
DROP INDEX IF EXISTS public.ix_prometheus_query_presets_category_id;
DROP INDEX IF EXISTS public.ix_prometheus_query_presets_metric_name;
DROP INDEX IF EXISTS public.ix_prometheus_query_presets_name;

-- Column types of a database upgraded from 26.4.
ALTER TABLE public.audit_logs ALTER COLUMN action_kind TYPE character varying(64);
ALTER TABLE public.role_permission_presets ALTER COLUMN permission TYPE smallint;

-- Foreign keys that alembic created without a name or with a short one.
ALTER TABLE public.deployment_revisions DROP CONSTRAINT IF EXISTS deployment_revisions_endpoint_fkey;
ALTER TABLE public.deployment_revisions DROP CONSTRAINT IF EXISTS fk_deployment_revisions_endpoint_endpoints;
ALTER TABLE public.deployment_revisions ADD CONSTRAINT fk_deployment_revisions_endpoint_endpoints FOREIGN KEY (endpoint) REFERENCES public.endpoints(id) ON DELETE CASCADE;

ALTER TABLE public.endpoint_tokens DROP CONSTRAINT IF EXISTS endpoint_tokens_endpoint_fkey;
ALTER TABLE public.endpoint_tokens DROP CONSTRAINT IF EXISTS fk_endpoint_tokens_endpoint_endpoints;
ALTER TABLE public.endpoint_tokens ADD CONSTRAINT fk_endpoint_tokens_endpoint_endpoints FOREIGN KEY (endpoint) REFERENCES public.endpoints(id) ON DELETE CASCADE;

ALTER TABLE public.entity_shares DROP CONSTRAINT IF EXISTS sharer_user_id;
ALTER TABLE public.entity_shares DROP CONSTRAINT IF EXISTS fk_entity_shares_sharer_user_id_users;
ALTER TABLE public.entity_shares ADD CONSTRAINT fk_entity_shares_sharer_user_id_users FOREIGN KEY (sharer_user_id) REFERENCES public.users(uuid) ON UPDATE CASCADE ON DELETE SET NULL;

ALTER TABLE public.kernels DROP CONSTRAINT IF EXISTS fk_kernels_image_id;
ALTER TABLE public.kernels DROP CONSTRAINT IF EXISTS fk_kernels_image_id_images;
ALTER TABLE public.kernels ADD CONSTRAINT fk_kernels_image_id_images FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE SET NULL;

ALTER TABLE public.login_sessions DROP CONSTRAINT IF EXISTS fk_login_sessions_login_client_type_id;
ALTER TABLE public.login_sessions DROP CONSTRAINT IF EXISTS fk_login_sessions_login_client_type_id_login_client_types;
ALTER TABLE public.login_sessions ADD CONSTRAINT fk_login_sessions_login_client_type_id_login_client_types FOREIGN KEY (login_client_type_id) REFERENCES public.login_client_types(id) ON DELETE SET NULL;

-- Primary keys. Renaming the index renames its constraint.
ALTER INDEX IF EXISTS public.pk_session_dependencies RENAME TO sess_dep_pk;
ALTER INDEX IF EXISTS public.pk_object_storage_namespace RENAME TO pk_storage_namespace;

-- Check constraints that alembic named with the naming convention prefix twice.
ALTER TABLE public.entity_membership_caps DROP CONSTRAINT IF EXISTS ck_entity_membership_caps_ck_entity_membership_caps_single_bit;
ALTER TABLE public.entity_membership_caps DROP CONSTRAINT IF EXISTS ck_entity_membership_caps_single_bit;
ALTER TABLE public.entity_membership_caps ADD CONSTRAINT ck_entity_membership_caps_single_bit CHECK (permission > 0 AND (permission::integer & (permission - 1)) = 0);
ALTER TABLE public.entity_membership_caps DROP CONSTRAINT IF EXISTS ck_entity_membership_caps_ck_entity_membership_caps_field_scope;
ALTER TABLE public.entity_membership_caps DROP CONSTRAINT IF EXISTS ck_entity_membership_caps_field_scope;
ALTER TABLE public.entity_membership_caps ADD CONSTRAINT ck_entity_membership_caps_field_scope CHECK (all_fields OR permission = ANY (ARRAY[1, 2]));
ALTER TABLE public.entity_membership_fields DROP CONSTRAINT IF EXISTS ck_entity_membership_fields_ck_entity_membership_fields_path;
ALTER TABLE public.entity_membership_fields DROP CONSTRAINT IF EXISTS ck_entity_membership_fields_path;
ALTER TABLE public.entity_membership_fields ADD CONSTRAINT ck_entity_membership_fields_path CHECK (path <> '');
ALTER TABLE public.permission_fields DROP CONSTRAINT IF EXISTS ck_permission_fields_ck_permission_fields_path;
ALTER TABLE public.permission_fields DROP CONSTRAINT IF EXISTS ck_permission_fields_path;
ALTER TABLE public.permission_fields ADD CONSTRAINT ck_permission_fields_path CHECK (path <> '');

-- Constraints and indexes that alembic has and 0001 does not.
ALTER TABLE public.login_sessions DROP CONSTRAINT IF EXISTS uq_login_sessions_session_token;
ALTER TABLE public.deployment_revision_presets DROP CONSTRAINT IF EXISTS fk_deployment_revision_presets_image_id_images;
ALTER TABLE public.deployment_revision_presets DROP CONSTRAINT IF EXISTS fk_deployment_revision_presets_runtime_variant_runtime_variants;
ALTER TABLE public.runtime_variant_presets DROP CONSTRAINT IF EXISTS fk_runtime_variant_presets_runtime_variant_runtime_variants;
DROP INDEX IF EXISTS public.ix_images_tag;
DROP INDEX IF EXISTS public.ix_image_name_architecture;
DROP INDEX IF EXISTS public.ix_image_image_tag_registry;
DROP INDEX IF EXISTS public.ix_image_alias_unique_ref;
DROP INDEX IF EXISTS public.ix_vfolders_creator_id;
DROP INDEX IF EXISTS public.ix_kernels_uuid_prefix;
DROP INDEX IF EXISTS public.ix_keypairs_resource_policy;

-- Indexes that 0001 has and alembic does not.
CREATE INDEX IF NOT EXISTS ix_kernels_status_role ON public.kernels USING btree (status, cluster_role);
CREATE INDEX IF NOT EXISTS ix_session_templates_type ON public.session_templates USING btree (type);
CREATE INDEX IF NOT EXISTS ix_session_templates_user_uuid ON public.session_templates USING btree (user_uuid);
CREATE INDEX IF NOT EXISTS ix_sessions_updated_order ON public.sessions USING btree (GREATEST('created_at', 'terminated_at'));
