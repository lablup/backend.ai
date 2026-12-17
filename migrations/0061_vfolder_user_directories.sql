-- The directory of a user in the vfolder `.local` of a project (BEP-1100): a field of the vfolder, one
-- row per vfolder and user, handled by its own Machine of the Manager worker. The API server records a
-- row as `creating` when a session that mounts the vfolder is created, and sets a `failed` row back to
-- `creating` unless its code is `owner_mismatch` or `vfolder_failed`. The worker moves `creating` to
-- `ready` or `failed` on the report of the Storage Proxy, or to `failed` when the vfolder is not
-- available. `failure_code` is the code of the failed row. The row goes with its vfolder or its user.

-- +goose Up

CREATE TABLE public.vfolder_user_directories (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    vfolder_id uuid NOT NULL,
    user_id uuid NOT NULL,
    state character varying(16) NOT NULL,
    failure_code character varying(64),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_vfolder_user_directories PRIMARY KEY (id),
    CONSTRAINT uq_vfolder_user_directories_vfolder_id UNIQUE (vfolder_id, user_id),
    CONSTRAINT fk_vfolder_user_directories_vfolder_id FOREIGN KEY (vfolder_id) REFERENCES public.vfolders(id) ON DELETE CASCADE,
    CONSTRAINT fk_vfolder_user_directories_user_id FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT ck_vfolder_user_directories_state CHECK (state IN ('creating', 'ready', 'failed')),
    CONSTRAINT ck_vfolder_user_directories_failure_code CHECK (state = 'failed' OR failure_code IS NULL)
);

CREATE INDEX ix_vfolder_user_directories_user_id ON public.vfolder_user_directories USING btree (user_id);

CREATE INDEX ix_vfolder_user_directories_creating ON public.vfolder_user_directories USING btree (id) WHERE state = 'creating';
