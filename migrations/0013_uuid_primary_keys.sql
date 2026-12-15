-- The primary key of domains, scaling_groups, agents and resource_slot_types becomes the UUID
-- column `id`; the name stays as a NOT NULL UNIQUE column. users.uuid becomes users.id, and the
-- tables several areas refer to take their v2 names. No value changes.

-- +goose Up

-- The foreign keys that refer to the four tables are dropped and added again below: the primary
-- keys they depend on change.
ALTER TABLE public.agent_installed_images DROP CONSTRAINT fk_agent_installed_images_agent_id_agents;
ALTER TABLE public.agent_resources DROP CONSTRAINT fk_agent_resources_agent_id_agents;
ALTER TABLE public.deployment_designated_agents DROP CONSTRAINT fk_deployment_designated_agents_agent_uuid_agents;
ALTER TABLE public.kernels DROP CONSTRAINT fk_kernels_agent_agents;
ALTER TABLE public.session_designated_agents DROP CONSTRAINT fk_session_designated_agents_agent_uuid_agents;
ALTER TABLE public.domain_container_registry_relations DROP CONSTRAINT fk_domain_container_registry_relations_domain_id_domains;
ALTER TABLE public.endpoint_tokens DROP CONSTRAINT fk_endpoint_tokens_domain_domains;
ALTER TABLE public.endpoints DROP CONSTRAINT fk_endpoints_domain_domains;
ALTER TABLE public.groups DROP CONSTRAINT fk_groups_domain_name_domains;
ALTER TABLE public.kernels DROP CONSTRAINT fk_kernels_domain_name_domains;
ALTER TABLE public.model_cards DROP CONSTRAINT fk_model_cards_domain_domains;
ALTER TABLE public.routings DROP CONSTRAINT fk_routings_domain_domains;
ALTER TABLE public.session_groups DROP CONSTRAINT fk_session_groups_domain_id_domains;
ALTER TABLE public.session_templates DROP CONSTRAINT fk_session_templates_domain_name_domains;
ALTER TABLE public.sessions DROP CONSTRAINT fk_sessions_domain_id_domains;
ALTER TABLE public.sessions DROP CONSTRAINT fk_sessions_domain_name_domains;
ALTER TABLE public.sgroups_for_domains DROP CONSTRAINT fk_sgroups_for_domains_domain_id_domains;
ALTER TABLE public.users DROP CONSTRAINT fk_users_domain_id_domains;
ALTER TABLE public.users DROP CONSTRAINT fk_users_domain_name_domains;
ALTER TABLE public.agent_resources DROP CONSTRAINT fk_agent_resources_slot_name_resource_slot_types;
ALTER TABLE public.deployment_revision_resource_slots DROP CONSTRAINT fk_dr_resource_slots_slot_name_resource_slot_types;
ALTER TABLE public.kernel_group_resource_slots DROP CONSTRAINT fk_kernel_group_resource_slots_slot_name_resource_slot_types;
ALTER TABLE public.model_card_resource_requirements DROP CONSTRAINT fk_mc_resource_req_slot_name_resource_slot_types;
ALTER TABLE public.preset_resource_slots DROP CONSTRAINT fk_preset_resource_slots_slot_name_resource_slot_types;
ALTER TABLE public.resource_allocations DROP CONSTRAINT fk_resource_allocations_slot_name_resource_slot_types;
ALTER TABLE public.agents DROP CONSTRAINT fk_agents_resource_group_id_scaling_groups;
ALTER TABLE public.agents DROP CONSTRAINT fk_agents_scaling_group_scaling_groups;
ALTER TABLE public.endpoints DROP CONSTRAINT fk_endpoints_resource_group_scaling_groups;
ALTER TABLE public.kernels DROP CONSTRAINT fk_kernels_resource_group_id_scaling_groups;
ALTER TABLE public.kernels DROP CONSTRAINT fk_kernels_scaling_group_scaling_groups;
ALTER TABLE public.resource_group_volume_offers DROP CONSTRAINT fk_resource_group_volume_offers_resource_group_id;
ALTER TABLE public.sessions DROP CONSTRAINT fk_sessions_resource_group_id_scaling_groups;
ALTER TABLE public.sessions DROP CONSTRAINT fk_sessions_scaling_group_name_scaling_groups;
ALTER TABLE public.sgroups_for_domains DROP CONSTRAINT fk_sgroups_for_domains_resource_group_id_scaling_groups;
ALTER TABLE public.sgroups_for_groups DROP CONSTRAINT fk_sgroups_for_groups_resource_group_id_scaling_groups;
ALTER TABLE public.sgroups_for_keypairs DROP CONSTRAINT fk_sgroups_for_keypairs_resource_group_id_scaling_groups;

-- agents.id (the name) becomes name and agents.uuid becomes id; the others become id.
ALTER TABLE public.agents RENAME COLUMN id TO name;
ALTER TABLE public.agents RENAME COLUMN uuid TO id;
ALTER TABLE public.resource_slot_types RENAME COLUMN uuid TO id;
ALTER TABLE public.users RENAME COLUMN uuid TO id;

-- The UUID becomes the primary key; the name keeps a NOT NULL UNIQUE constraint.
ALTER TABLE public.domains DROP CONSTRAINT pk_domains;
ALTER TABLE public.domains DROP CONSTRAINT uq_domains_id;
ALTER TABLE public.domains ADD CONSTRAINT pk_domains PRIMARY KEY (id);
ALTER TABLE public.domains ADD CONSTRAINT uq_domains_name UNIQUE (name);
ALTER TABLE public.domains ALTER COLUMN name SET NOT NULL;

ALTER TABLE public.scaling_groups DROP CONSTRAINT pk_scaling_groups;
ALTER TABLE public.scaling_groups DROP CONSTRAINT uq_scaling_groups_id;
ALTER TABLE public.scaling_groups ADD CONSTRAINT pk_scaling_groups PRIMARY KEY (id);
ALTER TABLE public.scaling_groups ADD CONSTRAINT uq_scaling_groups_name UNIQUE (name);
ALTER TABLE public.scaling_groups ALTER COLUMN name SET NOT NULL;

ALTER TABLE public.agents DROP CONSTRAINT pk_agents;
ALTER TABLE public.agents DROP CONSTRAINT uq_agents_uuid;
ALTER TABLE public.agents ADD CONSTRAINT pk_agents PRIMARY KEY (id);
ALTER TABLE public.agents ADD CONSTRAINT uq_agents_name UNIQUE (name);
ALTER TABLE public.agents ALTER COLUMN name SET NOT NULL;

ALTER TABLE public.resource_slot_types DROP CONSTRAINT pk_resource_slot_types;
ALTER TABLE public.resource_slot_types DROP CONSTRAINT uq_resource_slot_types_uuid;
ALTER TABLE public.resource_slot_types ADD CONSTRAINT pk_resource_slot_types PRIMARY KEY (id);
ALTER TABLE public.resource_slot_types ADD CONSTRAINT uq_resource_slot_types_slot_name UNIQUE (slot_name);
ALTER TABLE public.resource_slot_types ALTER COLUMN slot_name SET NOT NULL;

-- Table renames. A table keeps its constraints and indexes, renamed after the new table name.
ALTER TABLE public.groups RENAME TO projects;
ALTER TABLE public.projects RENAME CONSTRAINT fk_groups_creator_id_users TO fk_projects_creator_id_users;
ALTER TABLE public.projects RENAME CONSTRAINT fk_groups_resource_policy_project_resource_policies TO fk_projects_resource_policy_project_resource_policies;
ALTER TABLE public.projects RENAME CONSTRAINT pk_groups TO pk_projects;
ALTER TABLE public.projects RENAME CONSTRAINT uq_groups_name_domain_name TO uq_projects_name_domain_name;
ALTER INDEX public.ix_groups_domain_name RENAME TO ix_projects_domain_name;
ALTER INDEX public.ix_groups_status RENAME TO ix_projects_status;
ALTER INDEX public.uq_groups_personal_creator RENAME TO uq_projects_personal_creator;
ALTER TABLE public.scaling_groups RENAME TO resource_groups;
ALTER TABLE public.resource_groups RENAME CONSTRAINT pk_scaling_groups TO pk_resource_groups;
ALTER TABLE public.resource_groups RENAME CONSTRAINT uq_scaling_groups_name TO uq_resource_groups_name;
ALTER INDEX public.ix_scaling_groups_is_active RENAME TO ix_resource_groups_is_active;
ALTER INDEX public.ix_scaling_groups_is_public RENAME TO ix_resource_groups_is_public;
ALTER INDEX public.uq_scaling_groups_is_default RENAME TO uq_resource_groups_is_default;
ALTER TABLE public.endpoints RENAME TO deployments;
ALTER TABLE public.deployments RENAME CONSTRAINT fk_endpoints_project_groups TO fk_deployments_project_groups;
ALTER TABLE public.deployments RENAME CONSTRAINT pk_endpoints TO pk_deployments;
ALTER INDEX public.ix_endpoints_lifecycle_sub_step RENAME TO ix_deployments_lifecycle_sub_step;
ALTER INDEX public.ix_endpoints_resource_group RENAME TO ix_deployments_resource_group;
ALTER TABLE public.routings RENAME TO replicas;
ALTER TABLE public.replicas RENAME CONSTRAINT fk_routings_endpoint_endpoints TO fk_replicas_endpoint_endpoints;
ALTER TABLE public.replicas RENAME CONSTRAINT fk_routings_project_groups TO fk_replicas_project_groups;
ALTER TABLE public.replicas RENAME CONSTRAINT fk_routings_replica_group_id_replica_groups TO fk_replicas_replica_group_id_replica_groups;
ALTER TABLE public.replicas RENAME CONSTRAINT fk_routings_session_owner_users TO fk_replicas_session_owner_users;
ALTER TABLE public.replicas RENAME CONSTRAINT fk_routings_session_sessions TO fk_replicas_session_sessions;
ALTER TABLE public.replicas RENAME CONSTRAINT pk_routings TO pk_replicas;
ALTER TABLE public.replicas RENAME CONSTRAINT uq_routings_endpoint_session TO uq_replicas_endpoint_session;
ALTER INDEX public.ix_routings_replica_group_id RENAME TO ix_replicas_replica_group_id;
ALTER TABLE public.prometheus_query_presets RENAME TO metric_presets;
ALTER TABLE public.metric_presets RENAME CONSTRAINT fk_prometheus_query_presets_category_id_prometheus_quer_8a51 TO fk_metric_presets_category_id_prometheus_quer_8a51;
ALTER TABLE public.metric_presets RENAME CONSTRAINT pk_prometheus_query_presets TO pk_metric_presets;

-- The foreign keys on the new primary keys and the new unique name columns, with the delete and update rules they had.
ALTER TABLE public.agent_installed_images ADD CONSTRAINT fk_agent_installed_images_agent_id_agents FOREIGN KEY (agent_id) REFERENCES public.agents(name) ON DELETE CASCADE;
ALTER TABLE public.agent_resources ADD CONSTRAINT fk_agent_resources_agent_id_agents FOREIGN KEY (agent_id) REFERENCES public.agents(name) ON DELETE CASCADE;
ALTER TABLE public.deployment_designated_agents ADD CONSTRAINT fk_deployment_designated_agents_agent_uuid_agents FOREIGN KEY (agent_uuid) REFERENCES public.agents(id) ON DELETE CASCADE;
ALTER TABLE public.kernels ADD CONSTRAINT fk_kernels_agent_agents FOREIGN KEY (agent) REFERENCES public.agents(name);
ALTER TABLE public.session_designated_agents ADD CONSTRAINT fk_session_designated_agents_agent_uuid_agents FOREIGN KEY (agent_uuid) REFERENCES public.agents(id) ON DELETE CASCADE;
ALTER TABLE public.domain_container_registry_relations ADD CONSTRAINT fk_domain_container_registry_relations_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON DELETE CASCADE;
ALTER TABLE public.endpoint_tokens ADD CONSTRAINT fk_endpoint_tokens_domain_domains FOREIGN KEY (domain) REFERENCES public.domains(name) ON DELETE CASCADE;
ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_domain_domains FOREIGN KEY (domain) REFERENCES public.domains(name) ON DELETE RESTRICT;
ALTER TABLE public.projects ADD CONSTRAINT fk_projects_domain_name_domains FOREIGN KEY (domain_name) REFERENCES public.domains(name) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE public.kernels ADD CONSTRAINT fk_kernels_domain_name_domains FOREIGN KEY (domain_name) REFERENCES public.domains(name);
ALTER TABLE public.model_cards ADD CONSTRAINT fk_model_cards_domain_domains FOREIGN KEY (domain) REFERENCES public.domains(name) ON DELETE RESTRICT;
ALTER TABLE public.replicas ADD CONSTRAINT fk_replicas_domain_domains FOREIGN KEY (domain) REFERENCES public.domains(name) ON DELETE RESTRICT;
ALTER TABLE public.session_groups ADD CONSTRAINT fk_session_groups_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id);
ALTER TABLE public.session_templates ADD CONSTRAINT fk_session_templates_domain_name_domains FOREIGN KEY (domain_name) REFERENCES public.domains(name);
ALTER TABLE public.sessions ADD CONSTRAINT fk_sessions_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id);
ALTER TABLE public.sessions ADD CONSTRAINT fk_sessions_domain_name_domains FOREIGN KEY (domain_name) REFERENCES public.domains(name);
ALTER TABLE public.sgroups_for_domains ADD CONSTRAINT fk_sgroups_for_domains_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE public.users ADD CONSTRAINT fk_users_domain_id_domains FOREIGN KEY (domain_id) REFERENCES public.domains(id);
ALTER TABLE public.users ADD CONSTRAINT fk_users_domain_name_domains FOREIGN KEY (domain_name) REFERENCES public.domains(name);
ALTER TABLE public.agent_resources ADD CONSTRAINT fk_agent_resources_slot_name_resource_slot_types FOREIGN KEY (slot_name) REFERENCES public.resource_slot_types(slot_name);
ALTER TABLE public.deployment_revision_resource_slots ADD CONSTRAINT fk_dr_resource_slots_slot_name_resource_slot_types FOREIGN KEY (slot_name) REFERENCES public.resource_slot_types(slot_name);
ALTER TABLE public.kernel_group_resource_slots ADD CONSTRAINT fk_kernel_group_resource_slots_slot_name_resource_slot_types FOREIGN KEY (slot_name) REFERENCES public.resource_slot_types(slot_name);
ALTER TABLE public.model_card_resource_requirements ADD CONSTRAINT fk_mc_resource_req_slot_name_resource_slot_types FOREIGN KEY (slot_name) REFERENCES public.resource_slot_types(slot_name);
ALTER TABLE public.preset_resource_slots ADD CONSTRAINT fk_preset_resource_slots_slot_name_resource_slot_types FOREIGN KEY (slot_name) REFERENCES public.resource_slot_types(slot_name);
ALTER TABLE public.resource_allocations ADD CONSTRAINT fk_resource_allocations_slot_name_resource_slot_types FOREIGN KEY (slot_name) REFERENCES public.resource_slot_types(slot_name);
ALTER TABLE public.agents ADD CONSTRAINT fk_agents_resource_group_id_scaling_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id);
ALTER TABLE public.agents ADD CONSTRAINT fk_agents_scaling_group_scaling_groups FOREIGN KEY (scaling_group) REFERENCES public.resource_groups(name);
ALTER TABLE public.deployments ADD CONSTRAINT fk_deployments_resource_group_scaling_groups FOREIGN KEY (resource_group) REFERENCES public.resource_groups(name) ON DELETE RESTRICT;
ALTER TABLE public.kernels ADD CONSTRAINT fk_kernels_resource_group_id_scaling_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id);
ALTER TABLE public.kernels ADD CONSTRAINT fk_kernels_scaling_group_scaling_groups FOREIGN KEY (scaling_group) REFERENCES public.resource_groups(name);
ALTER TABLE public.resource_group_volume_offers ADD CONSTRAINT fk_resource_group_volume_offers_resource_group_id FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON DELETE CASCADE;
ALTER TABLE public.sessions ADD CONSTRAINT fk_sessions_resource_group_id_scaling_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id);
ALTER TABLE public.sessions ADD CONSTRAINT fk_sessions_scaling_group_name_scaling_groups FOREIGN KEY (scaling_group_name) REFERENCES public.resource_groups(name);
ALTER TABLE public.sgroups_for_domains ADD CONSTRAINT fk_sgroups_for_domains_resource_group_id_scaling_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE public.sgroups_for_groups ADD CONSTRAINT fk_sgroups_for_groups_resource_group_id_scaling_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON UPDATE CASCADE ON DELETE CASCADE;
ALTER TABLE public.sgroups_for_keypairs ADD CONSTRAINT fk_sgroups_for_keypairs_resource_group_id_scaling_groups FOREIGN KEY (resource_group_id) REFERENCES public.resource_groups(id) ON UPDATE CASCADE ON DELETE CASCADE;
