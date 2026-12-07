-- The WAL positions of the writes a read on a standby has to see (BEP-1094): one row per
-- user, and one row for the permission changes.

-- +goose Up

CREATE TABLE public.user_write_positions (
    user_id uuid NOT NULL,
    lsn pg_lsn NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_user_write_positions PRIMARY KEY (user_id),
    CONSTRAINT fk_user_write_positions_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(uuid) ON DELETE CASCADE
);

CREATE TABLE public.permission_write_position (
    id boolean DEFAULT true NOT NULL,
    lsn pg_lsn NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_permission_write_position PRIMARY KEY (id),
    CONSTRAINT ck_permission_write_position_single CHECK (id)
);

INSERT INTO public.permission_write_position (id, lsn) VALUES (true, '0/0');
