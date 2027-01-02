-- The values a deployment revision did not hold and the mark that its content is complete. The
-- worker builds the replicas of a complete revision from the revision alone and does not merge the
-- session profiles again. Every revision that exists stays incomplete.

-- +goose Up

ALTER TABLE public.deployment_revisions
    ADD COLUMN content_complete boolean NOT NULL DEFAULT false,
    -- NULL leaves the account to the agent.
    ADD COLUMN container_uid integer,
    ADD COLUMN container_main_gid integer,
    ADD COLUMN supplementary_gids integer[] NOT NULL DEFAULT '{}',
    ADD COLUMN use_sudo boolean NOT NULL DEFAULT false,
    -- NULL is the default delimiters.
    ADD COLUMN interpolation_delimiters jsonb,
    -- The ENTRYPOINT followed by the CMD of the image. NULL is not known: it is read from the image
    -- when a replica is made.
    ADD COLUMN image_command text[],
    -- The value of the label ai.backend.service-ports of the image, '' for none.
    ADD COLUMN image_service_ports text NOT NULL DEFAULT '';
