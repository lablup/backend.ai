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

-- A kernel that ended on its own leaves its Job, Pod, Secret and claim. kernels.released_at is set
-- when the deletion of what the kernel left was requested and succeeded (a termination request,
-- or the release of the worker); the partial index lists the ended kernels that wait for it. The
-- kernels that ended before this migration count as released.
ALTER TABLE public.kernels ADD COLUMN released_at timestamp with time zone DEFAULT now();

ALTER TABLE public.kernels ALTER COLUMN released_at DROP DEFAULT;

UPDATE public.kernels SET released_at = NULL WHERE state <> 'terminated';

CREATE INDEX ix_kernels_unreleased ON public.kernels USING btree (id) WHERE state = 'terminated' AND released_at IS NULL;
