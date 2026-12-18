-- The number of devices of an agent that several claims can share (an agent reports it with the
-- devices). A request of a memory share is placed only on an agent with a shareable device: on
-- another device each share would take the whole device. NULL is none, for a row
-- reported before the column.

-- +goose Up

ALTER TABLE public.agent_resources
    ADD COLUMN device_shareable integer,
    ADD CONSTRAINT ck_agent_resources_device_shareable CHECK (
        device_shareable IS NULL OR (device_count IS NOT NULL AND device_shareable >= 0 AND device_shareable <= device_count)
    );
