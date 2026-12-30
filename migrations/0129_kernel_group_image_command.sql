-- BAI-3452: a kernel group keeps the command of its image as it was when the session was created.
-- image_command is the ENTRYPOINT followed by the CMD, read only with runs_image_command: NULL is
-- a command the image did not have saved, and an empty array an image that has none. A group made
-- before runs none, so the Pod of its kernels does not change.

-- +goose Up

ALTER TABLE public.kernel_groups ADD COLUMN runs_image_command boolean NOT NULL DEFAULT false;
ALTER TABLE public.kernel_groups ADD COLUMN image_command text[];
