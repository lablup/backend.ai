-- The worker keys of the Storage Proxies (BEP-1100): the symmetric keys the Manager worker signs the
-- operation requests with and verifies the states with, one row per version. The key is stored in the
-- encrypted form of `domain/secret` under a key encryption key that only the config of the worker has.
-- The API server never reads this table: no role but the owner has a privilege on it, and the operator
-- grants SELECT and INSERT to the DB role of the worker only (migrations/AGENTS.md).
--
-- It also holds the attempt state of the Storage Proxy requests of the Manager worker: the attempt
-- number and the expiry of the request of an operation, written before the request is sent, so a
-- restart resumes from it and never sends an older attempt again. A row belongs to the runtime object
-- of the operation and goes with it when the vfolder is purged.

-- +goose Up

CREATE TABLE public.storage_proxy_worker_keys (
    storage_proxy_id uuid NOT NULL,
    version integer NOT NULL,
    encrypted_key text NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_proxy_worker_keys PRIMARY KEY (storage_proxy_id, version),
    CONSTRAINT ck_storage_proxy_worker_keys_version CHECK (version >= 1),
    CONSTRAINT ck_storage_proxy_worker_keys_encrypted CHECK (encrypted_key LIKE 'bai-enc:%')
);

REVOKE ALL ON TABLE public.storage_proxy_worker_keys FROM PUBLIC;

CREATE TABLE public.storage_proxy_attempts (
    runtime_object_id uuid NOT NULL,
    attempt integer NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    dead boolean DEFAULT false NOT NULL,
    unconfirmed boolean DEFAULT true NOT NULL,
    failures integer DEFAULT 0 NOT NULL,
    next_at timestamp with time zone,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_storage_proxy_attempts PRIMARY KEY (runtime_object_id),
    CONSTRAINT fk_storage_proxy_attempts_runtime_object FOREIGN KEY (runtime_object_id)
        REFERENCES public.runtime_objects(id) ON DELETE CASCADE,
    CONSTRAINT ck_storage_proxy_attempts_attempt CHECK (attempt >= 1),
    CONSTRAINT ck_storage_proxy_attempts_failures CHECK (failures >= 0)
);
