-- +goose Up

-- The usage of the quota scopes of a storage volume (BEP-1100). The Manager worker asks the
-- Storage Proxy to compute it: usage_operation_id is the computation that has not ended, and
-- usage_computed_at is when the stored usages were computed.
ALTER TABLE public.storage_volumes
    ADD COLUMN usage_operation_id character varying(128),
    ADD COLUMN usage_computed_at timestamp with time zone;

CREATE TABLE public.storage_volume_quota_scope_usages (
    storage_volume_id uuid NOT NULL,
    quota_scope_id character varying(64) NOT NULL,
    used_bytes bigint NOT NULL,
    CONSTRAINT pk_storage_volume_quota_scope_usages PRIMARY KEY (storage_volume_id, quota_scope_id),
    CONSTRAINT fk_storage_volume_quota_scope_usages_storage_volume_id FOREIGN KEY (storage_volume_id)
        REFERENCES public.storage_volumes(id) ON DELETE CASCADE,
    CONSTRAINT ck_storage_volume_quota_scope_usages_used_bytes CHECK (used_bytes >= 0)
);
