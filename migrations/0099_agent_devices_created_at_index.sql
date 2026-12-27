-- BEP-1105: the devices of a node are listed newest first.

-- +goose Up

CREATE INDEX ix_agent_devices_created_at ON public.agent_devices USING btree (created_at, id);
