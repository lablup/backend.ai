-- Indexes for the order inputs of the schema. The search checks every order field of a store with
-- searchtest.CheckOrderIndexes: an index (<column>, id) serves the order by the column, and a nullable
-- column that sorts NULL last in both directions also has (<column> DESC NULLS LAST, id DESC). An index on
-- the column alone, which an order index replaces, is dropped first.

-- Apply it with the manager and the worker stopped: building an index on a large table (sessions,
-- kernels) blocks the writes to it.

-- +goose Up

CREATE INDEX ix_storage_profiles_created_at ON public.storage_profiles USING btree (created_at, id);
CREATE INDEX ix_storage_groups_created_at ON public.storage_groups USING btree (created_at, id);
CREATE INDEX ix_storage_policies_created_at ON public.storage_policies USING btree (created_at, id);
CREATE INDEX ix_roles_name ON public.roles USING btree (name, id);
CREATE INDEX ix_role_presets_name ON public.role_presets USING btree (name, id);
CREATE INDEX ix_entity_shares_updated_at ON public.entity_shares USING btree (updated_at, id);
DROP INDEX public.ix_session_templates_name;
CREATE INDEX ix_session_templates_name ON public.session_templates USING btree (name, id);
DROP INDEX public.ix_vfolder_auto_mounts_deleted_at;
CREATE INDEX ix_vfolder_auto_mounts_deleted_at ON public.vfolder_auto_mounts USING btree (deleted_at, id);
DROP INDEX public.ix_vfolder_auto_mounts_mount_destination;
CREATE INDEX ix_vfolder_auto_mounts_mount_destination ON public.vfolder_auto_mounts USING btree (mount_destination, id);
CREATE INDEX ix_metric_presets_updated_at ON public.metric_presets USING btree (updated_at, id);
CREATE INDEX ix_metric_presets_name ON public.metric_presets USING btree (name, id);
CREATE INDEX ix_metric_preset_categories_updated_at ON public.metric_preset_categories USING btree (updated_at, id);
CREATE INDEX ix_client_ip_masking_policies_created_at ON public.client_ip_masking_policies USING btree (created_at, id);
CREATE INDEX ix_client_ip_masking_policies_updated_at ON public.client_ip_masking_policies USING btree (updated_at, id);
CREATE INDEX ix_ssh_keypairs_created_at ON public.ssh_keypairs USING btree (created_at, id);
CREATE INDEX ix_ssh_keypairs_updated_at ON public.ssh_keypairs USING btree (updated_at, id);
CREATE INDEX ix_resource_policies_created_at ON public.resource_policies USING btree (created_at, id);
CREATE INDEX ix_runtime_variant_presets_added_version_text ON public.runtime_variant_presets USING btree (added_version, id);
CREATE INDEX ix_runtime_variant_presets_deprecated_version_text ON public.runtime_variant_presets USING btree (deprecated_version, id);
CREATE INDEX ix_projects_name ON public.projects USING btree (name, id);
CREATE INDEX ix_deployment_access_tokens_created_at ON public.deployment_access_tokens USING btree (created_at, id);
CREATE INDEX ix_deployment_auto_scaling_rules_created_at ON public.deployment_auto_scaling_rules USING btree (created_at, id);
CREATE INDEX ix_deployment_auto_scaling_rules_updated_at ON public.deployment_auto_scaling_rules USING btree (updated_at, id);
CREATE INDEX ix_credentials_name ON public.credentials USING btree (name, id);
CREATE INDEX ix_container_registries_url ON public.container_registries USING btree (url, id);
DROP INDEX public.ix_artifact_registries_type;
CREATE INDEX ix_artifact_registries_type ON public.artifact_registries USING btree (type, id);
CREATE INDEX ix_networks_name ON public.networks USING btree (name, id);
CREATE INDEX ix_notification_channels_name ON public.notification_channels USING btree (name, id);
CREATE INDEX ix_notification_channels_updated_at ON public.notification_channels USING btree (updated_at, id);
CREATE INDEX ix_notification_rules_name ON public.notification_rules USING btree (name, id);
CREATE INDEX ix_notification_rules_updated_at ON public.notification_rules USING btree (updated_at, id);
CREATE INDEX ix_resource_presets_name ON public.resource_presets USING btree (name, id);
CREATE INDEX ix_scheduling_profiles_created_at ON public.scheduling_profiles USING btree (created_at, id);
CREATE INDEX ix_session_profiles_created_at ON public.session_profiles USING btree (created_at, id);
CREATE INDEX ix_auto_generated_files_path ON public.auto_generated_files USING btree (path, id);
CREATE INDEX ix_auto_generated_file_revisions_revision_number ON public.auto_generated_file_revisions USING btree (revision_number, id);
CREATE INDEX ix_auto_generated_file_revisions_created_at ON public.auto_generated_file_revisions USING btree (created_at, id);
CREATE INDEX ix_bootstrap_script_revisions_revision_number ON public.bootstrap_script_revisions USING btree (revision_number, id);
CREATE INDEX ix_bootstrap_script_revisions_created_at ON public.bootstrap_script_revisions USING btree (created_at, id);
CREATE INDEX ix_artifact_revisions_version ON public.artifact_revisions USING btree (version, id);
CREATE INDEX ix_artifact_revisions_size_bytes ON public.artifact_revisions USING btree (size_bytes, id);
CREATE INDEX ix_kernel_group_environ_key ON public.kernel_group_environ USING btree (key, id);
CREATE INDEX ix_kernel_group_vfolder_mounts_mount_destination ON public.kernel_group_vfolder_mounts USING btree (mount_destination, id);
CREATE INDEX ix_kernel_group_resource_slots_quantity ON public.kernel_group_resource_slots USING btree (quantity, id);
CREATE INDEX ix_kernels_state_changed_at ON public.kernels USING btree (state_changed_at, id);
CREATE INDEX ix_kernels_cluster_idx ON public.kernels USING btree (cluster_idx, id);
DROP INDEX public.ix_storage_volumes_deleted_at;
CREATE INDEX ix_storage_volumes_deleted_at ON public.storage_volumes USING btree (deleted_at, id);
CREATE INDEX ix_domain_usage_buckets_period_start ON public.domain_usage_buckets USING btree (period_start, id);
CREATE INDEX ix_project_usage_buckets_period_start ON public.project_usage_buckets USING btree (period_start, id);
CREATE INDEX ix_user_usage_buckets_period_start ON public.user_usage_buckets USING btree (period_start, id);
CREATE INDEX ix_resource_allocations_requested ON public.resource_allocations USING btree (requested, id);
CREATE INDEX ix_resource_allocations_used ON public.resource_allocations USING btree (used, id);
CREATE INDEX ix_sessions_tier ON public.sessions USING btree (tier, id);
CREATE INDEX ix_sessions_priority ON public.sessions USING btree (priority, id);
CREATE INDEX ix_sessions_state ON public.sessions USING btree (state, id);
CREATE INDEX ix_sessions_requested_starts_at ON public.sessions USING btree (requested_starts_at, id);
CREATE INDEX ix_entity_labels_created_at ON public.entity_labels USING btree (created_at, id);
CREATE INDEX ix_entity_labels_value ON public.entity_labels USING btree (value, id);
CREATE INDEX ix_domain_fair_shares_created_at ON public.domain_fair_shares USING btree (created_at, id);
CREATE INDEX ix_domain_fair_shares_fair_share_factor ON public.domain_fair_shares USING btree (fair_share_factor, id);
CREATE INDEX ix_project_fair_shares_created_at ON public.project_fair_shares USING btree (created_at, id);
CREATE INDEX ix_project_fair_shares_fair_share_factor ON public.project_fair_shares USING btree (fair_share_factor, id);
CREATE INDEX ix_user_fair_shares_created_at ON public.user_fair_shares USING btree (created_at, id);
CREATE INDEX ix_user_fair_shares_fair_share_factor ON public.user_fair_shares USING btree (fair_share_factor, id);
CREATE INDEX ix_idle_checkers_name ON public.idle_checkers USING btree (name, id);
CREATE INDEX ix_idle_checkers_type ON public.idle_checkers USING btree (type, id);
CREATE INDEX ix_idle_checkers_created_at ON public.idle_checkers USING btree (created_at, id);
CREATE INDEX ix_idle_checkers_updated_at ON public.idle_checkers USING btree (updated_at, id);

DROP INDEX public.ix_kernels_terminated_at;
CREATE INDEX ix_kernels_terminated_at ON public.kernels USING btree (terminated_at, id);
DROP INDEX public.ix_vfolders_deleted_at;
CREATE INDEX ix_vfolders_deleted_at ON public.vfolders USING btree (deleted_at, id);
DROP INDEX public.ix_agents_first_contact_at;
CREATE INDEX ix_agents_first_contact_at ON public.agents USING btree (first_contact_at, id);
DROP INDEX public.ix_agents_created_at;
CREATE INDEX ix_agents_created_at ON public.agents USING btree (created_at, id);
DROP INDEX public.ix_deployment_access_tokens_expires_at;
CREATE INDEX ix_deployment_access_tokens_expires_at ON public.deployment_access_tokens USING btree (expires_at, id);
DROP INDEX public.ix_resource_allocations_created_at;
CREATE INDEX ix_resource_allocations_created_at ON public.resource_allocations USING btree (created_at, id);
CREATE INDEX ix_entity_labels_key ON public.entity_labels USING btree (key, id);

CREATE INDEX ix_vfolder_auto_mounts_deleted_at_desc ON public.vfolder_auto_mounts USING btree (deleted_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_storage_volumes_deleted_at_desc ON public.storage_volumes USING btree (deleted_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_vfolders_deleted_at_desc ON public.vfolders USING btree (deleted_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_agents_first_contact_at_desc ON public.agents USING btree (first_contact_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_deployments_terminated_at_desc ON public.deployments USING btree (terminated_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_kernels_terminated_at_desc ON public.kernels USING btree (terminated_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_deployment_access_tokens_expires_at_desc ON public.deployment_access_tokens USING btree (expires_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_runtime_variant_presets_added_version_text_desc ON public.runtime_variant_presets USING btree (added_version DESC NULLS LAST, id DESC);
CREATE INDEX ix_runtime_variant_presets_deprecated_version_text_desc ON public.runtime_variant_presets USING btree (deprecated_version DESC NULLS LAST, id DESC);
CREATE INDEX ix_resource_allocations_used_desc ON public.resource_allocations USING btree (used DESC NULLS LAST, id DESC);
CREATE INDEX ix_sessions_started_at_desc ON public.sessions USING btree (started_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_sessions_terminated_at_desc ON public.sessions USING btree (terminated_at DESC NULLS LAST, id DESC);
CREATE INDEX ix_sessions_requested_starts_at_desc ON public.sessions USING btree (requested_starts_at DESC NULLS LAST, id DESC);

-- role_user_relations and idle_checker_bindings have no id column: the key ends the order.
CREATE INDEX ix_role_user_relations_granted_at ON public.role_user_relations USING btree (granted_at, user_id, role_id);
CREATE INDEX ix_idle_checker_bindings_created_at ON public.idle_checker_bindings USING btree (created_at, idle_checker_id, scope_type, scope_id);
CREATE INDEX ix_idle_checker_bindings_updated_at ON public.idle_checker_bindings USING btree (updated_at, idle_checker_id, scope_type, scope_id);
