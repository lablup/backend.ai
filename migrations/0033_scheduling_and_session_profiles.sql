-- The scheduling profile (the scheduler, preemption, fair share and deployment settings that
-- resource groups share) and the session profile (the values a session takes when its request
-- gives none). The tables are empty here; the migration of the resource groups fills them.

-- +goose Up

CREATE TABLE public.scheduling_profiles (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(256) NOT NULL,
    is_default boolean DEFAULT false NOT NULL,
    scheduler character varying(64) NOT NULL,
    scheduler_settings jsonb DEFAULT '{}' NOT NULL,
    agent_selector character varying(64) DEFAULT 'dispersed' NOT NULL,
    agent_selector_settings jsonb DEFAULT '{}' NOT NULL,
    pending_timeout_seconds double precision DEFAULT 0 NOT NULL,
    allow_fractional_resource_fragmentation boolean DEFAULT true NOT NULL,
    default_tier integer DEFAULT 10 NOT NULL,
    default_priority integer DEFAULT 0 NOT NULL,
    default_is_preemptible boolean DEFAULT true NOT NULL,
    default_agent_selection_policy character varying(16) DEFAULT 'preferred' NOT NULL,
    handler_options jsonb NOT NULL,
    deployment_default_agent_selection_policy character varying(16) DEFAULT 'preferred' NOT NULL,
    deployment_default_deploying_timeout_seconds integer DEFAULT 7200 NOT NULL,
    deployment_route_cleanup_target_statuses character varying(32)[] DEFAULT '{unhealthy}' NOT NULL,
    preemption_enabled boolean DEFAULT false NOT NULL,
    preemption_order character varying(32) DEFAULT 'oldest' NOT NULL,
    preemption_mode character varying(16) DEFAULT 'terminate' NOT NULL,
    preemption_min_runtime_seconds double precision DEFAULT 0 NOT NULL,
    preemption_victim_scope character varying(32) DEFAULT 'user' NOT NULL,
    fair_share_half_life_days integer DEFAULT 7 NOT NULL,
    fair_share_lookback_days integer DEFAULT 28 NOT NULL,
    fair_share_default_weight numeric(10,4) DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_scheduling_profiles PRIMARY KEY (id),
    CONSTRAINT uq_scheduling_profiles_name UNIQUE (name),
    CONSTRAINT ck_scheduling_profiles_scheduler_settings_object CHECK (jsonb_typeof(scheduler_settings) = 'object'),
    CONSTRAINT ck_scheduling_profiles_scheduler_settings_size CHECK (octet_length(scheduler_settings::text) <= 8192),
    CONSTRAINT ck_scheduling_profiles_agent_selector_settings_object CHECK (jsonb_typeof(agent_selector_settings) = 'object'),
    CONSTRAINT ck_scheduling_profiles_agent_selector_settings_size CHECK (octet_length(agent_selector_settings::text) <= 8192),
    CONSTRAINT ck_scheduling_profiles_preemption_order CHECK (preemption_order IN ('oldest', 'newest', 'fewest-sessions', 'smallest-resources')),
    CONSTRAINT ck_scheduling_profiles_preemption_mode CHECK (preemption_mode IN ('terminate', 'reschedule')),
    CONSTRAINT ck_scheduling_profiles_preemption_victim_scope CHECK (preemption_victim_scope IN ('user', 'project', 'domain', 'resource-group'))
);

CREATE UNIQUE INDEX uq_scheduling_profiles_is_default ON public.scheduling_profiles USING btree (is_default) WHERE is_default;

CREATE TABLE public.scheduling_profile_fair_share_weights (
    scheduling_profile_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    weight numeric(10,4) NOT NULL,
    CONSTRAINT pk_scheduling_profile_fair_share_weights PRIMARY KEY (scheduling_profile_id, resource_slot_type_id),
    CONSTRAINT fk_scheduling_profile_fair_share_weights_profile FOREIGN KEY (scheduling_profile_id) REFERENCES public.scheduling_profiles(id) ON DELETE CASCADE,
    CONSTRAINT fk_scheduling_profile_fair_share_weights_slot_type FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_scheduling_profile_fair_share_weights_slot_type ON public.scheduling_profile_fair_share_weights USING btree (resource_slot_type_id);

CREATE TABLE public.session_profiles (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    name character varying(256) NOT NULL,
    container_uid integer,
    container_main_gid integer,
    supplementary_gids integer[] DEFAULT '{}' NOT NULL,
    use_sudo boolean,
    cluster_mode character varying(16),
    interpolation_delimiters jsonb,
    kernel_image_id uuid,
    kernel_shared_memory bigint,
    kernel_environ jsonb DEFAULT '{}' NOT NULL,
    kernel_startup_command text,
    kernel_bootstrap_script text,
    kernel_batch_timeout_seconds integer,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_session_profiles PRIMARY KEY (id),
    CONSTRAINT uq_session_profiles_name UNIQUE (name),
    CONSTRAINT fk_session_profiles_kernel_image_id_images FOREIGN KEY (kernel_image_id) REFERENCES public.images(id) ON DELETE SET NULL,
    CONSTRAINT ck_session_profiles_container_uid CHECK (container_uid >= 0),
    CONSTRAINT ck_session_profiles_container_main_gid CHECK (container_main_gid >= 0)
);

CREATE INDEX ix_session_profiles_kernel_image_id ON public.session_profiles USING btree (kernel_image_id);

CREATE TABLE public.session_profile_kernel_slots (
    session_profile_id uuid NOT NULL,
    resource_slot_type_id uuid NOT NULL,
    quantity numeric(24,6) NOT NULL,
    CONSTRAINT pk_session_profile_kernel_slots PRIMARY KEY (session_profile_id, resource_slot_type_id),
    CONSTRAINT fk_session_profile_kernel_slots_session_profile FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE CASCADE,
    CONSTRAINT fk_session_profile_kernel_slots_slot_type FOREIGN KEY (resource_slot_type_id) REFERENCES public.resource_slot_types(id) ON DELETE RESTRICT
);

CREATE INDEX ix_session_profile_kernel_slots_slot_type ON public.session_profile_kernel_slots USING btree (resource_slot_type_id);

CREATE TABLE public.session_profile_mounts (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    session_profile_id uuid NOT NULL,
    vfolder_id uuid NOT NULL,
    mount_destination text,
    subpath text,
    mount_permission character varying(16),
    CONSTRAINT pk_session_profile_mounts PRIMARY KEY (id),
    CONSTRAINT fk_session_profile_mounts_session_profile FOREIGN KEY (session_profile_id) REFERENCES public.session_profiles(id) ON DELETE CASCADE,
    CONSTRAINT fk_session_profile_mounts_vfolder_id_vfolders FOREIGN KEY (vfolder_id) REFERENCES public.vfolders(id) ON DELETE CASCADE
);

CREATE INDEX ix_session_profile_mounts_session_profile_id ON public.session_profile_mounts USING btree (session_profile_id);
CREATE INDEX ix_session_profile_mounts_vfolder_id ON public.session_profile_mounts USING btree (vfolder_id);
