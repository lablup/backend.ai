-- The requests to delete images from the disk of an agent. The API server inserts a pending row with
-- its images and the worker sends it to the runtime of the agent and sets succeeded or failed.

-- +goose Up

CREATE TABLE public.agent_image_purges (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    agent_id uuid NOT NULL,
    status character varying(16) DEFAULT 'pending' NOT NULL,
    force boolean DEFAULT false NOT NULL,
    no_prune boolean DEFAULT false NOT NULL,
    error_message text,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_agent_image_purges PRIMARY KEY (id),
    CONSTRAINT fk_agent_image_purges_agent_id_agents FOREIGN KEY (agent_id) REFERENCES public.agents(id) ON DELETE CASCADE,
    CONSTRAINT ck_agent_image_purges_status CHECK (status IN ('pending', 'succeeded', 'failed')),
    CONSTRAINT ck_agent_image_purges_error_message_size CHECK (char_length(error_message) <= 4096)
);
CREATE INDEX ix_agent_image_purges_pending ON public.agent_image_purges USING btree (created_at, id) WHERE status = 'pending';
CREATE INDEX ix_agent_image_purges_agent_created_at ON public.agent_image_purges USING btree (agent_id, created_at DESC, id);

-- The images of a request in the order of the request. The name is the canonical name at the time of
-- the request and stays when the image row is deleted.
CREATE TABLE public.agent_image_purge_images (
    purge_id uuid NOT NULL,
    ordinal integer NOT NULL,
    image_id uuid,
    name text NOT NULL,
    error text,
    CONSTRAINT pk_agent_image_purge_images PRIMARY KEY (purge_id, ordinal),
    CONSTRAINT fk_agent_image_purge_images_purge_id_agent_image_purges FOREIGN KEY (purge_id) REFERENCES public.agent_image_purges(id) ON DELETE CASCADE,
    CONSTRAINT fk_agent_image_purge_images_image_id_images FOREIGN KEY (image_id) REFERENCES public.images(id) ON DELETE SET NULL,
    CONSTRAINT ck_agent_image_purge_images_ordinal_non_negative CHECK (ordinal >= 0),
    CONSTRAINT ck_agent_image_purge_images_error_size CHECK (char_length(error) <= 4096)
);
CREATE INDEX ix_agent_image_purge_images_image_id ON public.agent_image_purge_images USING btree (image_id);
