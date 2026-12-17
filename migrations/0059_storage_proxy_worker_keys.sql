-- The worker keys of the Storage Proxies (BEP-1100): the symmetric keys the Manager worker signs the
-- operation requests with and verifies the states with, one row per version. The key is stored in the
-- encrypted form of `domain/secret` under a key encryption key that only the config of the worker has.
-- The API server never reads this table: no role but the owner has a privilege on it, and the operator
-- grants SELECT and INSERT to the DB role of the worker only (migrations/AGENTS.md).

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
