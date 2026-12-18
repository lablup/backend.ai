-- The default network driver moves from the Manager option -network-driver to the resource group.
-- A group with no driver (NULL) creates no session-owned network, and a network create that
-- resolves to it is invalid, as a Manager started without the option was.

-- +goose Up

ALTER TABLE public.resource_groups
    ADD COLUMN network_driver character varying(64);
