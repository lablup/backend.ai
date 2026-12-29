-- +goose Up

-- Whether the Pod of the replica declares the ports of its revision. A replica made before this
-- column declares none, so the worker replaces it when its revision has ports.
ALTER TABLE public.replicas ADD COLUMN ports_declared boolean DEFAULT false NOT NULL;
