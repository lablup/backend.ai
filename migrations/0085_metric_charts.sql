-- +goose Up
CREATE TABLE public.metric_charts (
    id uuid DEFAULT public.uuid_generate_v7() NOT NULL,
    user_id uuid NOT NULL,
    target_type character varying(32) NOT NULL,
    target_id uuid,
    source character varying(32) NOT NULL,
    name character varying(256) NOT NULL,
    query text NOT NULL,
    unit character varying(32),
    rank integer DEFAULT 0 NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    updated_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT pk_metric_charts PRIMARY KEY (id),
    CONSTRAINT fk_metric_charts_user_id_users FOREIGN KEY (user_id) REFERENCES public.users(id) ON DELETE CASCADE,
    CONSTRAINT ck_metric_charts_target_type CHECK (target_type IN ('session', 'deployment', 'user', 'project', 'domain', 'agent', 'resource_group')),
    CONSTRAINT ck_metric_charts_source CHECK (source IN ('session_metric', 'agent_metric')),
    CONSTRAINT ck_metric_charts_agent_metric_target CHECK (source <> 'agent_metric' OR target_type IN ('agent', 'resource_group'))
);

CREATE INDEX ix_metric_charts_user_id ON public.metric_charts USING btree (user_id, rank, id);
CREATE INDEX ix_metric_charts_rank ON public.metric_charts USING btree (rank, id);
CREATE INDEX ix_metric_charts_name ON public.metric_charts USING btree (name, id);
CREATE INDEX ix_metric_charts_created_at ON public.metric_charts USING btree (created_at, id);
CREATE INDEX ix_metric_charts_updated_at ON public.metric_charts USING btree (updated_at, id);
