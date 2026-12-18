-- A volatile session of more than one kernel owns a network: the network is made with the session
-- and purged when the session ends (BEP-1099). networks.owner_session_id names the owner; the
-- network is not counted against the network limit of the project, and the network API refuses to
-- rename, purge or join it. A session that joins a network of its project stays persistent.

-- +goose Up

ALTER TABLE public.networks
    ADD COLUMN owner_session_id uuid,
    ADD CONSTRAINT fk_networks_owner_session_id_sessions FOREIGN KEY (owner_session_id) REFERENCES public.sessions(id) ON DELETE SET NULL;

CREATE UNIQUE INDEX ix_networks_owner_session_id ON public.networks USING btree (owner_session_id) WHERE owner_session_id IS NOT NULL;

ALTER TABLE public.sessions
    DROP CONSTRAINT ck_sessions_network_type,
    ADD CONSTRAINT ck_sessions_network_type CHECK (network_id IS NULL OR network_type IN ('persistent', 'volatile'));

-- The release of a kernel that ended on its own scans the kernel objects that are terminated and not
-- released.
CREATE INDEX ix_runtime_objects_unreleased_kernels ON public.runtime_objects USING btree (target_id)
    WHERE external_kind = 'kernel' AND observed_state = 'terminated' AND NOT COALESCE((observed ->> 'released')::boolean, false);
