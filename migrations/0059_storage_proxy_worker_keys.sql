-- The tables of the Manager worker for the Storage Proxies (BEP-1100): storage_proxy_worker_keys, the
-- keys that sign the operation requests, and storage_proxy_attempts, the attempt state of the requests.

-- +goose Up

-- The worker keys: the symmetric keys the Manager worker signs the operation requests with and verifies
-- the states with, one row per Storage Proxy and version. The key is stored in the encrypted form of
-- `domain/secret` under a key encryption key that only the config of the worker has. The API server never
-- reads this table: no role but the owner has a privilege on it, and the operator grants SELECT and INSERT
-- to the DB role of the worker only (migrations/docs/upgrade.md).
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

-- The attempt state of the Storage Proxy requests: the attempt number and the expiry of the request of an
-- operation, written before the request is sent, so a restart resumes from it and never sends an older
-- attempt again. A row belongs to the runtime object of the operation and goes with it when the vfolder is
-- purged. It is not secret; the operator grants SELECT, INSERT and UPDATE to the DB role of the worker.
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
