-- The connection of the chat of a user to an OpenAI compatible endpoint (BEP-1109): a field of the
-- user, with no graph node. `api_key` holds the stored form of a secret (BEP-1065) bound to the row
-- id. The rows go with their user.

-- +goose Up

CREATE TABLE public.chat_connections (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid NOT NULL,
    name character varying(64) NOT NULL,
    base_url character varying(2048) NOT NULL,
    api_key text,
    model character varying(256),
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_chat_connections PRIMARY KEY (id),
    CONSTRAINT fk_chat_connections_user_id FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT ck_chat_connections_name CHECK (char_length(name) BETWEEN 1 AND 64)
);

CREATE UNIQUE INDEX uq_chat_connections_user_id_name ON public.chat_connections USING btree (user_id, name);

CREATE INDEX ix_chat_connections_name ON public.chat_connections USING btree (name, id);

CREATE INDEX ix_chat_connections_created_at ON public.chat_connections USING btree (created_at, id);

CREATE INDEX ix_chat_connections_updated_at ON public.chat_connections USING btree (updated_at, id);
