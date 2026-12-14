-- The observation tables of the external execution environments (BEP-1087, "Observation
-- table"): one runtime_objects row per external object and the history of its observed state.

-- +goose Up

CREATE TABLE public.runtime_objects (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    external_kind character varying(64) NOT NULL,
    external_id character varying(320) NOT NULL,
    target_type character varying(64) NOT NULL,
    target_id uuid NOT NULL,
    observed_state character varying(32),
    observed_at timestamp with time zone,
    observed jsonb DEFAULT '{}' NOT NULL,
    CONSTRAINT pk_runtime_objects PRIMARY KEY (id),
    CONSTRAINT uq_runtime_objects_external UNIQUE (external_kind, external_id),
    CONSTRAINT uq_runtime_objects_id_target UNIQUE (id, target_type, target_id)
);

CREATE INDEX ix_runtime_objects_target ON public.runtime_objects USING btree (target_type, target_id);

CREATE TABLE public.runtime_observations (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    runtime_object_id uuid NOT NULL,
    target_type character varying(64) NOT NULL,
    target_id uuid NOT NULL,
    observed_state character varying(32) NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    observed jsonb DEFAULT '{}' NOT NULL,
    CONSTRAINT pk_runtime_observations PRIMARY KEY (id),
    CONSTRAINT fk_runtime_observations_runtime_object FOREIGN KEY (runtime_object_id, target_type, target_id)
        REFERENCES public.runtime_objects(id, target_type, target_id) ON UPDATE CASCADE ON DELETE CASCADE
);

CREATE INDEX ix_runtime_observations_target ON public.runtime_observations USING btree (target_id, created_at DESC, id DESC);
