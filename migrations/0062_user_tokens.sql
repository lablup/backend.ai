-- The tokens a server issues to a user (BEP-1093): a field of the user, one row per token. Only the
-- SHA-256 hash of the secret is stored; the row id is part of the token, so a request finds its row by
-- id and compares the hash. `kind` is `personal` or `cli`. A token never lives without an expiry. A
-- revoked token keeps its row and its `revoked_at`. An expired token keeps its name until it is revoked. The row goes with its user.

-- +goose Up

CREATE TABLE public.user_tokens (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid NOT NULL,
    kind character varying(16) NOT NULL,
    name character varying(64) NOT NULL,
    token_hash bytea NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    last_used_at timestamp with time zone,
    revoked_at timestamp with time zone,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_user_tokens PRIMARY KEY (id),
    CONSTRAINT fk_user_tokens_user_id FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT ck_user_tokens_kind CHECK (kind IN ('personal', 'cli')),
    CONSTRAINT ck_user_tokens_name CHECK (char_length(name) BETWEEN 1 AND 64),
    CONSTRAINT ck_user_tokens_token_hash CHECK (octet_length(token_hash) = 32),
    CONSTRAINT ck_user_tokens_expires_at CHECK (expires_at > created_at)
);

CREATE UNIQUE INDEX uq_user_tokens_user_id_name ON public.user_tokens USING btree (user_id, name) WHERE revoked_at IS NULL;

CREATE INDEX ix_user_tokens_created_at ON public.user_tokens USING btree (created_at, id);

CREATE INDEX ix_user_tokens_user_id ON public.user_tokens USING btree (user_id, created_at, id);
